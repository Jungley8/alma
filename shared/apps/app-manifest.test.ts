import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import {
    APP_DRIVERS,
    APP_GROUPS,
    APP_RISKS,
    APP_TCC_PERMISSIONS,
    APP_TRIGGER_INPUT_TYPES,
    APP_TRIGGER_MATCH_OPS,
    APP_TRIGGER_SOURCE_KINDS,
    APP_TRIGGER_TARGETS,
    APP_TRIGGER_VERIFY_KINDS,
    APPLE_NOTES_APP_ID,
    AppIntentError,
    classifyAppVerb,
    driverConflictMessage,
    expandAppIntentUrl,
    isM1CallAllowed,
    m1ConnectScopes,
    missingFieldMessage,
    parseAppManifest,
    urlSafeEncode,
    validateAppManifest,
    validateM1ScopeRequest,
    type AppManifest,
} from './app-manifest';
import schemaJson from './app.schema.json';

const REPO_ROOT = fileURLToPath(new URL('../..', import.meta.url));
const BUNDLED_DIR = join(REPO_ROOT, 'bundled-apps');
const EXPECTED_BUNDLED_IDS = ['apple-calendar', 'apple-notes', 'github', 'linear', 'slack', 'vscode'];

function readBundledJson(id: string): { text: string; raw: unknown; manifest: AppManifest } {
    const text = readFileSync(join(BUNDLED_DIR, id, 'app.json'), 'utf8');
    const raw = JSON.parse(text) as unknown;
    const parsed = parseAppManifest(text);
    expect(parsed.issues).toEqual([]);
    if (!parsed.manifest) throw new Error(`bundled app ${id} did not validate`);
    return { text, raw, manifest: parsed.manifest };
}

function clone<T>(value: T): T {
    return JSON.parse(JSON.stringify(value)) as T;
}

describe('app.json schema constants', () => {
    it('pins the six single drivers, including native-bridge', () => {
        expect(APP_DRIVERS).toEqual(['oauth-mcp', 'stdio-mcp', 'companion-ipc', 'browser-iab', 'macos-cu', 'native-bridge']);
        expect(APP_RISKS).toEqual(['read', 'draft', 'commit']);
        expect(APP_GROUPS).toEqual(['local', 'cloud']);
    });

    it('exports a JSON Schema whose enums and triggerTemplate match the TypeScript contract', () => {
        expect(schemaJson.$schema).toBe('https://json-schema.org/draft/2020-12/schema');
        expect(schemaJson.properties.schemaVersion).toEqual({ const: 1 });
        expect(schemaJson.properties.driver.enum).toEqual([...APP_DRIVERS]);
        expect(schemaJson.properties.group.enum).toEqual([...APP_GROUPS]);
        expect(schemaJson.properties.riskMap.additionalProperties.enum).toEqual([...APP_RISKS]);
        expect(schemaJson.$defs.localAuth.properties.tcc.items.enum).toEqual([...APP_TCC_PERMISSIONS]);
        expect(schemaJson.$defs.triggerTemplate.required).toEqual(['id', 'title', 'source', 'eventTypes', 'dedupeKey', 'prompt', 'targets']);
        expect(schemaJson.$defs.triggerTemplate.properties.targets.items.enum).toEqual([...APP_TRIGGER_TARGETS]);
        expect(schemaJson.$defs.triggerTemplate.properties.filterSchemaVersion).toEqual({ const: 1 });
        expect(schemaJson.$defs.triggerInput.properties.type.enum).toEqual([...APP_TRIGGER_INPUT_TYPES]);
        const matchLeaf = schemaJson.$defs.triggerMatch.oneOf[0] as { properties: { op: { enum: string[] } } };
        expect(matchLeaf.properties.op.enum).toEqual([...APP_TRIGGER_MATCH_OPS]);
        expect(schemaJson.$defs.triggerVerify.properties.kind.enum).toEqual([...APP_TRIGGER_VERIFY_KINDS]);
        const sourceKinds = schemaJson.$defs.triggerSource.oneOf.map((entry: { properties: { kind: { const: string } } }) => entry.properties.kind.const);
        expect(sourceKinds).toEqual([...APP_TRIGGER_SOURCE_KINDS]);
        expect(schemaJson.$defs.intentParam.properties.urlSafe).toEqual({ const: true });
        expect(schemaJson.properties.driver.enum).not.toContain('eventkit');
        expect(JSON.stringify(schemaJson)).not.toContain('fallback"');
    });
});

describe('bundled-apps', () => {
    it('ships exactly the first six apps, each with app.json and SKILL.md', () => {
        const ids = readdirSync(BUNDLED_DIR)
            .filter(name => statSync(join(BUNDLED_DIR, name)).isDirectory())
            .sort();
        expect(ids).toEqual(EXPECTED_BUNDLED_IDS);
        for (const id of ids) {
            const skill = readFileSync(join(BUNDLED_DIR, id, 'SKILL.md'), 'utf8');
            expect(skill).toMatch(/^---\nname: app-/);
            expect(skill).toContain('alma app');
        }
    });

    it.each(EXPECTED_BUNDLED_IDS)('%s validates against the single-driver contract', id => {
        const { raw, manifest } = readBundledJson(id);
        expect(validateAppManifest(raw)).toEqual({ ok: true, issues: [], manifest });
        expect(manifest.id).toBe(id);
        expect(typeof manifest.driver).toBe('string');
        expect((APP_DRIVERS as readonly string[]).includes(manifest.driver)).toBe(true);
    });

    it('declares exactly one "driver" key per bundled app.json (A2 grep)', () => {
        for (const id of EXPECTED_BUNDLED_IDS) {
            const { text } = readBundledJson(id);
            const matches = text.match(/"driver"\s*:/g) ?? [];
            expect(matches).toHaveLength(1);
            expect(text).not.toMatch(/"drivers"\s*:|"fallbackDriver"\s*:|"fallback"\s*:/);
        }
    });

    it('binds apple-notes to read-only macos-cu and never mixes in EventKit', () => {
        const { raw, manifest } = readBundledJson(APPLE_NOTES_APP_ID);
        expect(manifest.driver).toBe('macos-cu');
        expect(manifest.endpoint).toEqual({ kind: 'macos-cu', bundleId: 'com.apple.Notes' });
        expect(Object.values(manifest.riskMap).every(risk => risk === 'read')).toBe(true);
        expect(JSON.stringify(raw).toLowerCase()).not.toContain('eventkit');
        expect(manifest.auth.kind).toBe('local');
    });

    it('uses native-bridge only for Apple Calendar (EventKit via caltool)', () => {
        const { manifest } = readBundledJson('apple-calendar');
        expect(manifest.driver).toBe('native-bridge');
        expect(manifest.endpoint).toEqual({ kind: 'native-bridge', bundleId: 'com.apple.iCal', bridge: 'caltool' });
        expect(manifest.auth.kind === 'local' && manifest.auth.tcc).toEqual(['calendar']);
    });

    it('splits read/write scopes on cloud apps and never requests writes or offline_access in M1', () => {
        for (const id of ['github', 'linear', 'slack']) {
            const { manifest } = readBundledJson(id);
            expect(manifest.group).toBe('cloud');
            expect(manifest.driver).toBe('oauth-mcp');
            expect(manifest.auth.kind).toBe('oauth');
            if (manifest.auth.kind !== 'oauth') throw new Error('expected oauth auth');
            expect(manifest.auth.readScopes.length).toBeGreaterThan(0);
            expect(manifest.auth.writeScopes.length).toBeGreaterThan(0);
            expect(manifest.auth.resource).toMatch(/^https:\/\//);
            expect(manifest.auth.authorizationServer).toMatch(/^https:\/\//);
            expect(manifest.auth.pkce).toBe('S256');
            const writeSet = new Set(manifest.auth.writeScopes);
            for (const scope of manifest.auth.readScopes) {
                expect(writeSet.has(scope)).toBe(false);
                expect(scope).not.toBe('offline_access');
            }
            const issued = m1ConnectScopes(manifest);
            expect(issued).toEqual(manifest.auth.readScopes);
            expect(validateM1ScopeRequest(manifest, issued)).toEqual([]);
            for (const writeScope of manifest.auth.writeScopes) {
                const issues = validateM1ScopeRequest(manifest, [writeScope]);
                expect(issues.length).toBeGreaterThan(0);
            }
        }
    });

    it('marks every verb read/draft/commit and fails closed on undeclared verbs', () => {
        for (const id of EXPECTED_BUNDLED_IDS) {
            const { manifest } = readBundledJson(id);
            const risks = Object.values(manifest.riskMap);
            expect(risks.length).toBeGreaterThan(0);
            for (const risk of risks) expect(APP_RISKS).toContain(risk);
            expect(risks).toContain('read');
            expect(classifyAppVerb(manifest, 'not.declared')).toBe('commit');
            expect(isM1CallAllowed(manifest, 'not.declared')).toBe(false);
        }
        const vscode = readBundledJson('vscode').manifest;
        expect(vscode.riskMap.preview_patch).toBe('draft');
        expect(classifyAppVerb(vscode, 'apply_edit')).toBe('commit');
        expect(isM1CallAllowed(vscode, 'apply_edit')).toBe(false);
        expect(isM1CallAllowed(vscode, 'active_context')).toBe(true);
    });

    it('declares triggers with source/match/dedupeKey/prompt/targets/filter inputs (M1 declaration only)', () => {
        const triggerCounts: Record<string, number> = {};
        for (const id of EXPECTED_BUNDLED_IDS) {
            const { manifest } = readBundledJson(id);
            const triggers = manifest.triggers ?? [];
            triggerCounts[id] = triggers.length;
            for (const trigger of triggers) {
                expect(trigger.source.kind).toBeTruthy();
                expect(trigger.eventTypes.length).toBeGreaterThan(0);
                expect(trigger.match).toBeDefined();
                expect(trigger.dedupeKey.length).toBeGreaterThan(0);
                expect(trigger.prompt.length).toBeGreaterThan(0);
                expect(trigger.targets.length).toBeGreaterThan(0);
                expect(trigger.inputs?.length ?? 0).toBeGreaterThan(0);
                expect(trigger.filterSchemaVersion).toBe(1);
            }
        }
        expect(triggerCounts).toEqual({ 'apple-calendar': 1, 'apple-notes': 0, github: 2, linear: 1, slack: 1, vscode: 0 });
    });

    it('declares apple-notes URL intents with scheme whitelist and urlSafe parameters', () => {
        const { manifest } = readBundledJson(APPLE_NOTES_APP_ID);
        const intent = manifest.intents?.[0];
        expect(intent).toBeDefined();
        if (!intent) return;
        expect(intent.schemes).toEqual(['notes', 'applenotes']);
        expect(intent.params.every(param => param.urlSafe)).toBe(true);
        const url = expandAppIntentUrl(manifest, 'show-note', { identifier: 'p123/abc=' });
        expect(url).toBe('notes://showNote?identifier=p123%2Fabc%3D');
        expect(() => expandAppIntentUrl(manifest, 'show-note', { identifier: 'bad space' })).toThrow(AppIntentError);
        expect(() => expandAppIntentUrl(manifest, 'show-note', {})).toThrow(/缺少必填参数/);
        expect(() => expandAppIntentUrl(manifest, 'show-note', { identifier: 'ok', extra: '1' })).toThrow(/不接受参数/);
        expect(() => expandAppIntentUrl(manifest, 'nope', {})).toThrow(AppIntentError);
    });
});

describe('validateAppManifest negative cases', () => {
    const github = readBundledJson('github').raw as Record<string, unknown>;

    it('rejects a missing required field with the pinned failure copy', () => {
        const broken = clone(github) as Record<string, unknown>;
        delete (broken.auth as Record<string, unknown>).readScopes;
        const result = validateAppManifest(broken);
        expect(result.ok).toBe(false);
        expect(result.issues.map(issue => issue.message)).toContain(missingFieldMessage('github', 'auth.readScopes'));
        expect(missingFieldMessage('github', 'auth.readScopes')).toBe('应用包声明缺失必需字段: github.auth.readScopes');

        const noName = clone(github) as Record<string, unknown>;
        delete noName.name;
        expect(validateAppManifest(noName).issues.map(issue => issue.message)).toContain('应用包声明缺失必需字段: github.name');
    });

    it('rejects an unknown driver enum value', () => {
        const broken = clone(github) as Record<string, unknown>;
        broken.driver = 'eventkit';
        const result = validateAppManifest(broken);
        expect(result.ok).toBe(false);
        expect(result.issues.some(issue => issue.code === 'INVALID_DRIVER')).toBe(true);
    });

    it('rejects a driver declared as an array with the pinned conflict copy', () => {
        const broken = clone(github) as Record<string, unknown>;
        broken.driver = ['oauth-mcp', 'macos-cu'];
        const result = validateAppManifest(broken);
        expect(result.ok).toBe(false);
        expect(result.issues.map(issue => issue.message)).toContain('驱动声明冲突: github 同时声明 oauth-mcp 与 macos-cu');
        expect(driverConflictMessage('github', 'oauth-mcp', 'macos-cu')).toBe('驱动声明冲突: github 同时声明 oauth-mcp 与 macos-cu');
    });

    it('rejects a fallback driver key alongside driver', () => {
        const broken = clone(github) as Record<string, unknown>;
        broken.fallbackDriver = 'stdio-mcp';
        const result = validateAppManifest(broken);
        expect(result.ok).toBe(false);
        expect(result.issues.map(issue => issue.message)).toContain('驱动声明冲突: github 同时声明 oauth-mcp 与 stdio-mcp');
    });

    it('rejects a single-element driver array as not single-valued', () => {
        const broken = clone(github) as Record<string, unknown>;
        broken.driver = ['oauth-mcp'];
        const result = validateAppManifest(broken);
        expect(result.issues.some(issue => issue.code === 'DRIVER_NOT_SINGLE')).toBe(true);
    });

    it('rejects apple-notes bound to anything but read-only macos-cu', () => {
        const notes = readBundledJson(APPLE_NOTES_APP_ID).raw as Record<string, unknown>;
        const wrongDriver = clone(notes) as Record<string, unknown>;
        wrongDriver.driver = 'native-bridge';
        expect(validateAppManifest(wrongDriver).issues.map(issue => issue.message)).toContain('驱动声明冲突: apple-notes 同时声明 native-bridge 与 macos-cu');

        const writeVerb = clone(notes) as Record<string, unknown>;
        (writeVerb.riskMap as Record<string, string>).create_note = 'commit';
        const result = validateAppManifest(writeVerb);
        expect(result.ok).toBe(false);
        expect(result.issues.some(issue => issue.code === 'APPLE_NOTES_BINDING')).toBe(true);

        const eventkitEndpoint = clone(notes) as Record<string, unknown>;
        eventkitEndpoint.endpoint = { kind: 'native-bridge', bundleId: 'com.apple.Notes', bridge: 'caltool' };
        expect(validateAppManifest(eventkitEndpoint).ok).toBe(false);
    });

    it('rejects a write scope mixed into the M1 read path', () => {
        const overlap = clone(github) as Record<string, unknown>;
        const auth = overlap.auth as Record<string, unknown>;
        auth.readScopes = [...(auth.readScopes as string[]), 'repo'];
        const result = validateAppManifest(overlap);
        expect(result.ok).toBe(false);
        expect(result.issues.some(issue => issue.code === 'SCOPE_OVERLAP')).toBe(true);
        expect(validateM1ScopeRequest(readBundledJson('github').manifest, ['repo']).some(issue => issue.code === 'SCOPE_OVERLAP')).toBe(true);
    });

    it('rejects offline_access and wildcard scopes', () => {
        for (const scope of ['offline_access', '*']) {
            const broken = clone(github) as Record<string, unknown>;
            (broken.auth as Record<string, unknown>).readScopes = [scope];
            const result = validateAppManifest(broken);
            expect(result.ok).toBe(false);
            expect(result.issues.some(issue => issue.code === 'SCOPE_FORBIDDEN')).toBe(true);
            expect(validateM1ScopeRequest(readBundledJson('github').manifest, [scope]).some(issue => issue.code === 'SCOPE_FORBIDDEN')).toBe(true);
        }
    });

    it('rejects endpoint kind that does not match the declared driver', () => {
        const broken = clone(github) as Record<string, unknown>;
        broken.endpoint = { kind: 'stdio-mcp', command: 'npx' };
        const result = validateAppManifest(broken);
        expect(result.ok).toBe(false);
        expect(result.issues.some(issue => issue.code === 'DRIVER_ENDPOINT_MISMATCH')).toBe(true);
    });

    it('rejects invalid risk values and undeclared intent verbs', () => {
        const brokenRisk = clone(github) as Record<string, unknown>;
        (brokenRisk.riskMap as Record<string, string>)['issues.create'] = 'write';
        expect(validateAppManifest(brokenRisk).issues.some(issue => issue.code === 'RISK_INVALID')).toBe(true);

        const notes = readBundledJson(APPLE_NOTES_APP_ID).raw as Record<string, unknown>;
        const badVerb = clone(notes) as Record<string, unknown>;
        (badVerb.intents as Array<Record<string, unknown>>)[0].verb = 'create_note';
        expect(validateAppManifest(badVerb).issues.some(issue => issue.code === 'INTENT_INVALID')).toBe(true);
    });

    it('rejects intents on a non-macos-cu driver', () => {
        const broken = clone(github) as Record<string, unknown>;
        broken.intents = [
            {
                id: 'open',
                verb: 'issues.get',
                urlTemplate: 'github://issue/{number}',
                schemes: ['github'],
                params: [{ name: 'number', required: true, urlSafe: true }],
            },
        ];
        const result = validateAppManifest(broken);
        expect(result.ok).toBe(false);
        expect(result.issues.some(issue => issue.code === 'INTENT_INVALID')).toBe(true);
    });

    it('rejects URL schemes and parameters outside the intent whitelist', () => {
        const base = readBundledJson(APPLE_NOTES_APP_ID).raw as Record<string, unknown>;

        const badScheme = clone(base) as Record<string, unknown>;
        ((badScheme.intents as Array<Record<string, unknown>>)[0] as Record<string, unknown>).urlTemplate = 'evil://showNote?identifier={identifier}';
        expect(
            validateAppManifest(badScheme).issues.some(
                issue => issue.message === 'URL scheme 不在 CFBundleURLSchemes 白名单内: apple-notes.intents.0.schemes 缺少 evil'
            )
        ).toBe(true);

        const notUrlSafe = clone(base) as Record<string, unknown>;
        const intent = (notUrlSafe.intents as Array<Record<string, unknown>>)[0];
        ((intent.params as Array<Record<string, unknown>>)[0] as Record<string, unknown>).urlSafe = false;
        expect(validateAppManifest(notUrlSafe).issues.some(issue => /urlSafe/.test(issue.message))).toBe(true);

        const unknownParam = clone(base) as Record<string, unknown>;
        ((unknownParam.intents as Array<Record<string, unknown>>)[0] as Record<string, unknown>).urlTemplate =
            'notes://showNote?identifier={identifier}&token={token}';
        expect(validateAppManifest(unknownParam).issues.some(issue => issue.code === 'INTENT_INVALID')).toBe(true);

        const schemePlaceholder = clone(base) as Record<string, unknown>;
        ((schemePlaceholder.intents as Array<Record<string, unknown>>)[0] as Record<string, unknown>).urlTemplate =
            '{scheme}://showNote?identifier={identifier}';
        const schemeResult = validateAppManifest(schemePlaceholder);
        expect(schemeResult.ok).toBe(false);
        expect(schemeResult.issues.some(issue => /必须以 <scheme>:\/\//.test(issue.message))).toBe(true);
    });

    it('rejects trigger templates that break the trigger-bus contract', () => {
        const github = readBundledJson('github').raw as Record<string, unknown>;

        const wrongProvider = clone(github) as Record<string, unknown>;
        (wrongProvider.triggers as Array<Record<string, Record<string, unknown>>>)[0].source.provider = 'linear.issue';
        expect(validateAppManifest(wrongProvider).issues.some(issue => issue.field === 'triggers.0.source.provider')).toBe(true);

        const freeTextPrompt = clone(github) as Record<string, unknown>;
        (freeTextPrompt.triggers as Array<Record<string, unknown>>)[0].prompt = '{{event.body}}';
        expect(validateAppManifest(freeTextPrompt).issues.some(issue => /自由文本投影 event\.body/.test(issue.message))).toBe(true);

        const badOp = clone(github) as Record<string, unknown>;
        const match = (badOp.triggers as Array<Record<string, { all: Array<Record<string, unknown>> }>>)[0].match;
        match.all[0].op = 'eval';
        expect(validateAppManifest(badOp).issues.some(issue => issue.code === 'TRIGGER_INVALID')).toBe(true);

        const unknownInput = clone(github) as Record<string, unknown>;
        (unknownInput.triggers as Array<Record<string, unknown>>)[0].dedupeKey = 'gh:{{input.nope}}';
        expect(validateAppManifest(unknownInput).issues.some(issue => /未声明的 input: nope/.test(issue.message))).toBe(true);

        const wrongSourceKind = clone(github) as Record<string, unknown>;
        (wrongSourceKind.triggers as Array<Record<string, Record<string, unknown>>>)[0].source.kind = 'outbound-ws';
        expect(validateAppManifest(wrongSourceKind).issues.some(issue => issue.code === 'TRIGGER_INVALID')).toBe(true);

        const calendar = readBundledJson('apple-calendar').raw as Record<string, unknown>;
        const missingMinMax = clone(calendar) as Record<string, unknown>;
        (missingMinMax.triggers as Array<Record<string, Array<Record<string, unknown>>>>)[0].inputs[1].min = undefined;
        expect(validateAppManifest(missingMinMax).issues.some(issue => issue.code === 'TRIGGER_INVALID')).toBe(true);
    });

    it('rejects unknown top-level fields and malformed JSON', () => {
        const extra = clone(github) as Record<string, unknown>;
        extra.widget = { type: 'iframe' };
        expect(validateAppManifest(extra).issues.some(issue => issue.code === 'UNKNOWN_FIELD')).toBe(true);

        const parsed = parseAppManifest('{ not json');
        expect(parsed.ok).toBe(false);
        expect(parsed.issues[0].message).toMatch(/不是合法 JSON/);
    });

    it('encodes URL intent values urlSafe', () => {
        expect(urlSafeEncode("a/b c&d=e'f!g(h)i*j")).toBe('a%2Fb%20c%26d%3De%27f%21g%28h%29i%2Aj');
        expect(urlSafeEncode('x?y#z')).toBe('x%3Fy%23z');
    });
});
