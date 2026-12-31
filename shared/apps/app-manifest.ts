/**
 * Connected Apps — single-driver `app.json` contract (M1).
 *
 * One app manifest lives at `bundled-apps/<id>/app.json` (built in) or
 * `~/.config/alma/apps/<id>/app.json` (user installed) next to its `SKILL.md`.
 * The manifest declares exactly one `driver`; there is no fallback driver.
 *
 * M1 rules enforced here (and by `shared/apps/app.schema.json`):
 *   - `driver` is one of six values and is declared as a single string.
 *   - `apple-notes` is bound to the read-only `macos-cu` driver.
 *   - `auth.readScopes` and `auth.writeScopes` are separate; M1 connect issues
 *     `readScopes` only, and `offline_access` / `*` never appear in either list.
 *   - `riskMap` marks every verb `read | draft | commit`; an undeclared verb
 *     fails closed as `commit`.
 *   - `triggers[]` is declaration-only in M1 (runtime lands in M2) and matches
 *     the `triggerTemplate` contract in `design/connected-apps/trigger-bus.md`.
 *   - `intents[]` (macos-cu only) declare a URL template, a parameter
 *     whitelist, and the `CFBundleURLSchemes` allowlist; every parameter is
 *     `urlSafe` encoded when expanded.
 */
import appSchema from './app.schema.json';

export const APP_MANIFEST_SCHEMA_VERSION = 1;

export const APP_DRIVERS = ['oauth-mcp', 'stdio-mcp', 'companion-ipc', 'browser-iab', 'macos-cu', 'native-bridge'] as const;
export type AppDriver = (typeof APP_DRIVERS)[number];

export const APP_RISKS = ['read', 'draft', 'commit'] as const;
export type AppRisk = (typeof APP_RISKS)[number];

export const APP_GROUPS = ['local', 'cloud'] as const;
export type AppGroup = (typeof APP_GROUPS)[number];

export const APP_TCC_PERMISSIONS = ['accessibility', 'screenCapture', 'calendar', 'automation'] as const;
export type AppTccPermission = (typeof APP_TCC_PERMISSIONS)[number];

export const APP_TRIGGER_TARGETS = ['thread', 'bot', 'room', 'herdr'] as const;
export type AppTriggerTarget = (typeof APP_TRIGGER_TARGETS)[number];

export const APP_TRIGGER_SOURCE_KINDS = ['cursor-poll', 'outbound-ws', 'local-watch', 'relay-webhook'] as const;
export type AppTriggerSourceKind = (typeof APP_TRIGGER_SOURCE_KINDS)[number];

export const APP_TRIGGER_INPUT_TYPES = ['string', 'repo', 'enum', 'bool', 'integer', 'glob', 'time', 'calendar'] as const;
export type AppTriggerInputType = (typeof APP_TRIGGER_INPUT_TYPES)[number];

export const APP_TRIGGER_MATCH_OPS = ['eq', 'neq', 'in', 'nin', 'contains', 'startsWith', 'endsWith', 'matches', 'exists', 'gt', 'gte', 'lt', 'lte'] as const;
export type AppTriggerMatchOp = (typeof APP_TRIGGER_MATCH_OPS)[number];

export const APP_TRIGGER_VERIFY_KINDS = ['github', 'stripe', 'slack', 'hmac-sha256', 'standard', 'token'] as const;
export type AppTriggerVerifyKind = (typeof APP_TRIGGER_VERIFY_KINDS)[number];

export const APP_TRIGGER_PROVIDERS: Record<AppTriggerSourceKind, readonly string[]> = {
    'cursor-poll': ['github.workflow_run', 'github.issue_comment', 'github.pull_request', 'github.issues', 'linear.issue', 'gcal.event'],
    'outbound-ws': ['slack.socket_mode', 'feishu.ws'],
    'local-watch': [],
    'relay-webhook': ['github', 'stripe', 'slack', 'generic'],
};

export const APP_TRIGGER_WATCHERS = ['calendar-soon', 'path-changed', 'herdr-exit'] as const;

/** Which trigger source kinds a driver may declare (trigger-bus.md §3.8 rule 3). */
export const DRIVER_TRIGGER_SOURCE_KINDS: Record<AppDriver, readonly AppTriggerSourceKind[]> = {
    'oauth-mcp': ['cursor-poll', 'outbound-ws', 'relay-webhook'],
    'stdio-mcp': ['relay-webhook'],
    'companion-ipc': ['local-watch'],
    'browser-iab': ['local-watch'],
    'macos-cu': ['local-watch'],
    'native-bridge': ['cursor-poll', 'local-watch'],
};

/** The only endpoint kind each single driver accepts. */
export const DRIVER_ENDPOINT_KIND: Record<AppDriver, AppEndpoint['kind']> = {
    'oauth-mcp': 'remote-mcp',
    'stdio-mcp': 'stdio-mcp',
    'companion-ipc': 'ide-ipc',
    'browser-iab': 'browser-iab',
    'macos-cu': 'macos-cu',
    'native-bridge': 'native-bridge',
};

/** Provider namespace a bundled cloud App may declare triggers for. */
export const APP_PROVIDER_NAMESPACE: Record<string, string> = {
    github: 'github',
    linear: 'linear',
    slack: 'slack',
    'apple-calendar': 'gcal',
};

export const APPLE_NOTES_APP_ID = 'apple-notes';
export const APPLE_NOTES_DRIVER: AppDriver = 'macos-cu';

export const DEFAULT_APP_RISK: AppRisk = 'commit';
export const FORBIDDEN_SCOPES: readonly string[] = ['offline_access', '*'];

/** Event projections a trigger prompt / dedupeKey may reference (never free text). */
export const SAFE_EVENT_FIELDS: readonly string[] = ['type', 'id', 'version', 'occurredAt', 'repo', 'url', 'count', 'conclusion', 'status', 'action'];

export const APP_MANIFEST_SCHEMA = appSchema as Record<string, unknown>;

export interface AppOAuthAuth {
    kind: 'oauth';
    readScopes: string[];
    writeScopes: string[];
    resource?: string;
    authorizationServer?: string;
    pkce: 'S256';
}

export interface AppLocalAuth {
    kind: 'local';
    readScopes: [];
    writeScopes: [];
    tcc: AppTccPermission[];
}

export type AppAuth = AppOAuthAuth | AppLocalAuth;

export interface AppRemoteMcpEndpoint {
    kind: 'remote-mcp';
    url: string;
}

export interface AppStdioMcpEndpoint {
    kind: 'stdio-mcp';
    command: string;
    args?: string[];
    env?: string[];
}

export interface AppIdeIpcEndpoint {
    kind: 'ide-ipc';
    bundleId: string;
    socketName: string;
}

export interface AppBrowserIabEndpoint {
    kind: 'browser-iab';
    origin: string;
}

export interface AppMacosCuEndpoint {
    kind: 'macos-cu';
    bundleId: string;
}

export interface AppNativeBridgeEndpoint {
    kind: 'native-bridge';
    bundleId: string;
    bridge: 'caltool';
}

export type AppEndpoint = AppRemoteMcpEndpoint | AppStdioMcpEndpoint | AppIdeIpcEndpoint | AppBrowserIabEndpoint | AppMacosCuEndpoint | AppNativeBridgeEndpoint;

export interface AppTriggerInput {
    key: string;
    label: string;
    type: AppTriggerInputType;
    required?: boolean;
    default?: string | number | boolean;
    choices?: string[];
    pattern?: string;
    placeholder?: string;
    help?: string;
    min?: number;
    max?: number;
}

export interface AppTriggerSource {
    kind: AppTriggerSourceKind;
    provider?: string;
    watcher?: string;
    defaults?: Record<string, unknown>;
    syncChallenge?: boolean;
}

export interface AppTriggerVerify {
    kind: AppTriggerVerifyKind;
    header?: string;
    toleranceSec?: number;
    challengeResponse?: boolean;
}

export interface AppTriggerMatchLeaf {
    field: string;
    op: AppTriggerMatchOp;
    value?: unknown;
}

export interface AppTriggerMatchGroup {
    all?: AppTriggerMatchNode[];
    any?: AppTriggerMatchNode[];
}

export type AppTriggerMatchNode = AppTriggerMatchLeaf | AppTriggerMatchGroup;

export interface AppTriggerDeclaration {
    id: string;
    title: string;
    description?: string;
    source: AppTriggerSource;
    eventTypes: string[];
    /** `filterSchema` (trigger-bus.md §3.4): the typed inputs that drive the MyGo form. */
    inputs?: AppTriggerInput[];
    match?: AppTriggerMatchNode;
    dedupeKey: string;
    prompt: string;
    targets: AppTriggerTarget[];
    limits?: Record<string, number>;
    verify?: AppTriggerVerify | null;
    filterSchemaVersion?: 1;
}

export interface AppIntentParam {
    name: string;
    required?: boolean;
    pattern?: string;
    maxLength?: number;
    urlSafe: true;
}

export interface AppUrlIntent {
    id: string;
    verb: string;
    urlTemplate: string;
    schemes: string[];
    bundleId?: string;
    params: AppIntentParam[];
}

export interface AppManifest {
    schemaVersion: typeof APP_MANIFEST_SCHEMA_VERSION;
    id: string;
    name: string;
    description?: string;
    icon: string;
    group: AppGroup;
    driver: AppDriver;
    auth: AppAuth;
    endpoint: AppEndpoint;
    riskMap: Record<string, AppRisk>;
    triggers?: AppTriggerDeclaration[];
    intents?: AppUrlIntent[];
}

export type ManifestIssueCode =
    | 'INVALID_TYPE'
    | 'MISSING_FIELD'
    | 'UNKNOWN_FIELD'
    | 'INVALID_VALUE'
    | 'INVALID_DRIVER'
    | 'DRIVER_NOT_SINGLE'
    | 'DRIVER_CONFLICT'
    | 'DRIVER_ENDPOINT_MISMATCH'
    | 'APPLE_NOTES_BINDING'
    | 'AUTH_INVALID'
    | 'SCOPE_INVALID'
    | 'SCOPE_OVERLAP'
    | 'SCOPE_FORBIDDEN'
    | 'RISK_INVALID'
    | 'TRIGGER_INVALID'
    | 'INTENT_INVALID';

export interface ManifestIssue {
    code: ManifestIssueCode;
    field: string;
    message: string;
}

export interface ManifestValidationResult {
    ok: boolean;
    issues: ManifestIssue[];
    manifest?: AppManifest;
}

/** Fixed visible failure copy — byte-for-byte the strings pinned by the M1 acceptance cards. */
export function missingFieldMessage(appId: string, field: string): string {
    return `应用包声明缺失必需字段: ${appId}.${field}`;
}

export function driverConflictMessage(appId: string, first: string, second: string): string {
    return `驱动声明冲突: ${appId} 同时声明 ${first} 与 ${second}`;
}

const ID_RE = /^[a-z0-9][a-z0-9-]{1,62}$/;
const VERB_RE = /^[a-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)*$/;
const SCOPE_RE = /^[A-Za-z0-9][A-Za-z0-9:._/-]*$/;
const EVENT_TYPE_RE = /^[a-z][a-z0-9_.-]{1,62}$/;
const INPUT_KEY_RE = /^[a-z][A-Za-z0-9]{0,31}$/;
const MATCH_FIELD_RE = /^[A-Za-z0-9_.]{1,64}$/;
const PARAM_NAME_RE = /^[a-z][A-Za-z0-9]{0,31}$/;
const SCHEME_RE = /^[a-z][a-z0-9+.-]*$/;
const SOCKET_NAME_RE = /^[a-z0-9][a-z0-9-]{1,62}$/;
const ENV_NAME_RE = /^[A-Z][A-Z0-9_]*$/;
const HEADER_RE = /^[A-Za-z0-9-]{1,40}$/;
const HTTPS_RE = /^https:\/\/[^\s]+$/;
const URL_TEMPLATE_SCHEME_RE = /^([a-z][a-z0-9+.-]*):\/\//;

const TOP_LEVEL_KEYS = new Set(['schemaVersion', 'id', 'name', 'description', 'icon', 'group', 'driver', 'auth', 'endpoint', 'riskMap', 'triggers', 'intents']);
const DUAL_DRIVER_KEYS = ['drivers', 'fallbackDriver', 'fallback'] as const;
const REQUIRED_TOP_LEVEL_KEYS = ['schemaVersion', 'id', 'name', 'icon', 'group', 'driver', 'auth', 'endpoint', 'riskMap'] as const;

type JsonRecord = Record<string, unknown>;

const isRecord = (value: unknown): value is JsonRecord => typeof value === 'object' && value !== null && !Array.isArray(value);
const isNonEmptyString = (value: unknown): value is string => typeof value === 'string' && value.trim().length > 0;
const isStringArray = (value: unknown): value is string[] => Array.isArray(value) && value.every(item => typeof item === 'string');

function describeDriverValue(value: unknown): string {
    if (typeof value === 'string') return value;
    if (Array.isArray(value)) return value.filter(item => typeof item === 'string').join(' + ') || JSON.stringify(value);
    return JSON.stringify(value) ?? String(value);
}

function rejectUnknownKeys(value: JsonRecord, allowed: readonly string[], appId: string, prefix: string, push: PushIssue): void {
    const allowedSet = new Set(allowed);
    for (const key of Object.keys(value)) {
        if (!allowedSet.has(key)) push('UNKNOWN_FIELD', joinField(prefix, key), `未知字段: ${appId}.${joinField(prefix, key)}`);
    }
}

function joinField(prefix: string, key: string): string {
    return prefix ? `${prefix}.${key}` : key;
}

type PushIssue = (code: ManifestIssueCode, field: string, message: string) => void;

export function validateAppManifest(raw: unknown): ManifestValidationResult {
    const issues: ManifestIssue[] = [];
    const push: PushIssue = (code, field, message) => {
        issues.push({ code, field, message });
    };

    if (!isRecord(raw)) {
        push('INVALID_TYPE', '$', '应用包声明必须是 JSON 对象');
        return { ok: false, issues, manifest: undefined };
    }

    const appId = isNonEmptyString(raw.id) ? raw.id : '<unknown>';

    for (const key of Object.keys(raw)) {
        if (!TOP_LEVEL_KEYS.has(key) && !(DUAL_DRIVER_KEYS as readonly string[]).includes(key)) {
            push('UNKNOWN_FIELD', key, `未知字段: ${appId}.${key}`);
        }
    }

    for (const key of REQUIRED_TOP_LEVEL_KEYS) {
        if (key === 'driver') continue;
        const value = raw[key];
        if (value === undefined || value === null || (typeof value === 'string' && value.trim() === '')) {
            push('MISSING_FIELD', key, missingFieldMessage(appId, key));
        }
    }

    if (raw.schemaVersion !== undefined && raw.schemaVersion !== APP_MANIFEST_SCHEMA_VERSION) {
        push('INVALID_VALUE', 'schemaVersion', `${appId}.schemaVersion 必须为 ${APP_MANIFEST_SCHEMA_VERSION}`);
    }
    if (isNonEmptyString(raw.id) && !ID_RE.test(raw.id)) {
        push('INVALID_VALUE', 'id', `${appId}.id 必须匹配 ${ID_RE.source}`);
    }
    if (isNonEmptyString(raw.name) && raw.name.length > 60) {
        push('INVALID_VALUE', 'name', `${appId}.name 超过 60 字符`);
    }
    if (raw.description !== undefined && (typeof raw.description !== 'string' || raw.description.length > 200)) {
        push('INVALID_VALUE', 'description', `${appId}.description 必须是 ≤200 字符的字符串`);
    }
    if (isNonEmptyString(raw.icon) && raw.icon.length > 120) {
        push('INVALID_VALUE', 'icon', `${appId}.icon 超过 120 字符`);
    }
    if (raw.group !== undefined && !(APP_GROUPS as readonly string[]).includes(raw.group as string)) {
        push('INVALID_VALUE', 'group', `${appId}.group 必须是 ${APP_GROUPS.join(' | ')}`);
    }

    const driver = validateDriverField(raw, appId, push);
    validateAuthField(raw.auth, appId, driver, push);
    validateEndpointField(raw.endpoint, appId, driver, push);
    const riskMap = validateRiskMap(raw.riskMap, appId, push);

    if (raw.triggers !== undefined) {
        validateTriggers(raw.triggers, appId, driver, push);
    }
    if (raw.intents !== undefined) {
        validateIntents(raw.intents, appId, driver, riskMap, push);
    }

    const ok = issues.length === 0;
    return { ok, issues, manifest: ok ? (raw as unknown as AppManifest) : undefined };
}

export function parseAppManifest(text: string): ManifestValidationResult {
    let parsed: unknown;
    try {
        parsed = JSON.parse(text);
    } catch (error) {
        const detail = error instanceof Error ? error.message : String(error);
        return {
            ok: false,
            issues: [{ code: 'INVALID_TYPE', field: '$', message: `app.json 不是合法 JSON: ${detail}` }],
            manifest: undefined,
        };
    }
    return validateAppManifest(parsed);
}

function validateDriverField(raw: JsonRecord, appId: string, push: PushIssue): AppDriver | undefined {
    const declared = raw.driver;
    const dualKeys = DUAL_DRIVER_KEYS.filter(key => raw[key] !== undefined && raw[key] !== null);

    if (Array.isArray(declared)) {
        const values = declared.filter(item => typeof item === 'string') as string[];
        if (values.length >= 2) {
            push('DRIVER_CONFLICT', 'driver', driverConflictMessage(appId, values[0], values[1]));
        } else if (declared.length === 1) {
            push('DRIVER_NOT_SINGLE', 'driver', `驱动声明非法: ${appId}.driver 必须是单个字符串，不能是数组`);
        } else {
            push('MISSING_FIELD', 'driver', missingFieldMessage(appId, 'driver'));
        }
        for (const key of dualKeys) {
            push('DRIVER_CONFLICT', key, driverConflictMessage(appId, describeDriverValue(declared), describeDriverValue(raw[key])));
        }
        return undefined;
    }

    if (!isNonEmptyString(declared)) {
        push('MISSING_FIELD', 'driver', missingFieldMessage(appId, 'driver'));
        for (const key of dualKeys) {
            push('DRIVER_CONFLICT', key, driverConflictMessage(appId, 'unknown', describeDriverValue(raw[key])));
        }
        return undefined;
    }

    if (dualKeys.length > 0) {
        for (const key of dualKeys) {
            push('DRIVER_CONFLICT', key, driverConflictMessage(appId, declared, describeDriverValue(raw[key])));
        }
        return undefined;
    }

    if (!(APP_DRIVERS as readonly string[]).includes(declared)) {
        push('INVALID_DRIVER', 'driver', `驱动声明非法: ${appId}.driver=${declared} 不在枚举 ${APP_DRIVERS.join('|')} 内`);
        return undefined;
    }

    const driver = declared as AppDriver;
    if (appId === APPLE_NOTES_APP_ID && driver !== APPLE_NOTES_DRIVER) {
        push('DRIVER_CONFLICT', 'driver', driverConflictMessage(appId, driver, APPLE_NOTES_DRIVER));
        return undefined;
    }
    return driver;
}

function validateAuthField(raw: unknown, appId: string, driver: AppDriver | undefined, push: PushIssue): void {
    if (raw === undefined || raw === null) return; // already reported as missing
    if (!isRecord(raw)) {
        push('AUTH_INVALID', 'auth', `${appId}.auth 必须是对象`);
        return;
    }
    const kind = raw.kind;
    if (kind !== 'oauth' && kind !== 'local') {
        push('AUTH_INVALID', 'auth.kind', `${appId}.auth.kind 必须是 oauth 或 local`);
        return;
    }

    if (driver !== undefined) {
        const expectedKind = driver === 'oauth-mcp' ? 'oauth' : 'local';
        if (kind !== expectedKind) {
            push('AUTH_INVALID', 'auth.kind', `${appId}: 驱动 ${driver} 要求 auth.kind=${expectedKind}`);
        }
    }

    const readScopes = raw.readScopes;
    const writeScopes = raw.writeScopes;

    if (readScopes === undefined || readScopes === null) {
        push('MISSING_FIELD', 'auth.readScopes', missingFieldMessage(appId, 'auth.readScopes'));
    } else if (!isStringArray(readScopes)) {
        push('AUTH_INVALID', 'auth.readScopes', `${appId}.auth.readScopes 必须是字符串数组`);
    }
    if (writeScopes === undefined || writeScopes === null) {
        push('MISSING_FIELD', 'auth.writeScopes', missingFieldMessage(appId, 'auth.writeScopes'));
    } else if (!isStringArray(writeScopes)) {
        push('AUTH_INVALID', 'auth.writeScopes', `${appId}.auth.writeScopes 必须是字符串数组`);
    }

    if (kind === 'oauth') {
        rejectUnknownKeys(raw, ['kind', 'readScopes', 'writeScopes', 'resource', 'authorizationServer', 'pkce'], appId, 'auth', push);
        if (raw.pkce !== 'S256') {
            push('AUTH_INVALID', 'auth.pkce', `${appId}.auth.pkce 必须为 S256`);
        }
        for (const field of ['resource', 'authorizationServer'] as const) {
            const value = raw[field];
            if (value !== undefined && (typeof value !== 'string' || !HTTPS_RE.test(value))) {
                push('AUTH_INVALID', `auth.${field}`, `${appId}.auth.${field} 必须是 https URL`);
            }
        }
    } else {
        rejectUnknownKeys(raw, ['kind', 'readScopes', 'writeScopes', 'tcc'], appId, 'auth', push);
        if (Array.isArray(readScopes) && readScopes.length > 0) {
            push('AUTH_INVALID', 'auth.readScopes', `${appId}: 本地驱动不允许声明 readScopes`);
        }
        if (Array.isArray(writeScopes) && writeScopes.length > 0) {
            push('AUTH_INVALID', 'auth.writeScopes', `${appId}: 本地驱动不允许声明 writeScopes`);
        }
        if (!Array.isArray(raw.tcc) || raw.tcc.some(item => !(APP_TCC_PERMISSIONS as readonly string[]).includes(item as string))) {
            push('AUTH_INVALID', 'auth.tcc', `${appId}.auth.tcc 必须是 ${APP_TCC_PERMISSIONS.join(' | ')} 的子集`);
        }
    }

    const readList = isStringArray(readScopes) ? readScopes : [];
    const writeList = isStringArray(writeScopes) ? writeScopes : [];
    validateScopeList(readList, 'auth.readScopes', appId, push);
    validateScopeList(writeList, 'auth.writeScopes', appId, push);

    const writeSet = new Set(writeList);
    for (const scope of readList) {
        if (writeSet.has(scope)) {
            push('SCOPE_OVERLAP', `auth.readScopes.${scope}`, `写 scope 混入 M1 读路径: ${appId}.auth.readScopes 与 auth.writeScopes 同时声明 ${scope}`);
        }
    }
}

function validateScopeList(scopes: readonly string[], field: string, appId: string, push: PushIssue): void {
    const seen = new Set<string>();
    for (const scope of scopes) {
        if (FORBIDDEN_SCOPES.includes(scope)) {
            push('SCOPE_FORBIDDEN', field, `禁止的 scope: ${appId}.${field} 不得包含 ${scope}`);
            continue;
        }
        if (!SCOPE_RE.test(scope) || scope.length > 96) {
            push('SCOPE_INVALID', field, `scope 非法: ${appId}.${field} 含非法值 ${JSON.stringify(scope)}`);
        }
        if (seen.has(scope)) {
            push('SCOPE_INVALID', field, `重复的 scope: ${appId}.${field} 含重复值 ${scope}`);
        }
        seen.add(scope);
    }
}

function validateEndpointField(raw: unknown, appId: string, driver: AppDriver | undefined, push: PushIssue): void {
    if (raw === undefined || raw === null) return;
    if (!isRecord(raw)) {
        push('INVALID_TYPE', 'endpoint', `${appId}.endpoint 必须是对象`);
        return;
    }
    const kind = raw.kind;
    if (!isNonEmptyString(kind)) {
        push('MISSING_FIELD', 'endpoint.kind', missingFieldMessage(appId, 'endpoint.kind'));
        return;
    }

    const expected = driver !== undefined ? DRIVER_ENDPOINT_KIND[driver] : undefined;
    if (expected !== undefined && kind !== expected) {
        push('DRIVER_ENDPOINT_MISMATCH', 'endpoint.kind', driverConflictMessage(appId, driver as string, kind));
    }

    switch (kind) {
        case 'remote-mcp': {
            rejectUnknownKeys(raw, ['kind', 'url'], appId, 'endpoint', push);
            if (!isNonEmptyString(raw.url)) {
                push('MISSING_FIELD', 'endpoint.url', missingFieldMessage(appId, 'endpoint.url'));
            } else if (!HTTPS_RE.test(raw.url)) {
                push('INVALID_VALUE', 'endpoint.url', `${appId}.endpoint.url 必须是 https URL`);
            }
            break;
        }
        case 'stdio-mcp': {
            rejectUnknownKeys(raw, ['kind', 'command', 'args', 'env'], appId, 'endpoint', push);
            if (!isNonEmptyString(raw.command)) {
                push('MISSING_FIELD', 'endpoint.command', missingFieldMessage(appId, 'endpoint.command'));
            }
            if (raw.args !== undefined && !isStringArray(raw.args)) {
                push('INVALID_VALUE', 'endpoint.args', `${appId}.endpoint.args 必须是字符串数组`);
            }
            if (raw.env !== undefined && (!isStringArray(raw.env) || raw.env.some(item => !ENV_NAME_RE.test(item)))) {
                push('INVALID_VALUE', 'endpoint.env', `${appId}.endpoint.env 只能声明环境变量名`);
            }
            break;
        }
        case 'ide-ipc': {
            rejectUnknownKeys(raw, ['kind', 'bundleId', 'socketName'], appId, 'endpoint', push);
            if (!isNonEmptyString(raw.bundleId)) {
                push('MISSING_FIELD', 'endpoint.bundleId', missingFieldMessage(appId, 'endpoint.bundleId'));
            }
            if (!isNonEmptyString(raw.socketName)) {
                push('MISSING_FIELD', 'endpoint.socketName', missingFieldMessage(appId, 'endpoint.socketName'));
            } else if (!SOCKET_NAME_RE.test(raw.socketName)) {
                push('INVALID_VALUE', 'endpoint.socketName', `${appId}.endpoint.socketName 必须匹配 ${SOCKET_NAME_RE.source}`);
            }
            break;
        }
        case 'browser-iab': {
            rejectUnknownKeys(raw, ['kind', 'origin'], appId, 'endpoint', push);
            if (!isNonEmptyString(raw.origin)) {
                push('MISSING_FIELD', 'endpoint.origin', missingFieldMessage(appId, 'endpoint.origin'));
            } else if (!HTTPS_RE.test(raw.origin)) {
                push('INVALID_VALUE', 'endpoint.origin', `${appId}.endpoint.origin 必须是 https origin`);
            }
            break;
        }
        case 'macos-cu': {
            rejectUnknownKeys(raw, ['kind', 'bundleId'], appId, 'endpoint', push);
            if (!isNonEmptyString(raw.bundleId)) {
                push('MISSING_FIELD', 'endpoint.bundleId', missingFieldMessage(appId, 'endpoint.bundleId'));
            }
            break;
        }
        case 'native-bridge': {
            rejectUnknownKeys(raw, ['kind', 'bundleId', 'bridge'], appId, 'endpoint', push);
            if (!isNonEmptyString(raw.bundleId)) {
                push('MISSING_FIELD', 'endpoint.bundleId', missingFieldMessage(appId, 'endpoint.bundleId'));
            }
            if (raw.bridge !== 'caltool') {
                push('INVALID_VALUE', 'endpoint.bridge', `${appId}.endpoint.bridge 必须为 caltool`);
            }
            break;
        }
        default:
            push('INVALID_VALUE', 'endpoint.kind', `${appId}.endpoint.kind=${kind} 不是合法端点类型`);
    }
}

function validateRiskMap(raw: unknown, appId: string, push: PushIssue): Record<string, AppRisk> {
    const riskMap: Record<string, AppRisk> = {};
    if (raw === undefined || raw === null) return riskMap;
    if (!isRecord(raw)) {
        push('RISK_INVALID', 'riskMap', `${appId}.riskMap 必须是对象`);
        return riskMap;
    }
    const isAppleNotes = appId === APPLE_NOTES_APP_ID;
    for (const [verb, risk] of Object.entries(raw)) {
        if (!VERB_RE.test(verb) || verb.length > 64) {
            push('RISK_INVALID', `riskMap.${verb}`, `verb 名非法: ${appId}.riskMap.${verb}`);
            continue;
        }
        if (!(APP_RISKS as readonly string[]).includes(risk as string)) {
            push('RISK_INVALID', `riskMap.${verb}`, `riskMap 值非法: ${appId}.riskMap.${verb}=${JSON.stringify(risk)} 必须是 read | draft | commit`);
            continue;
        }
        const tier = risk as AppRisk;
        if (isAppleNotes && tier !== 'read') {
            push('APPLE_NOTES_BINDING', `riskMap.${verb}`, `${APPLE_NOTES_APP_ID} 必须保持只读: ${appId}.riskMap.${verb}=${tier}`);
            continue;
        }
        riskMap[verb] = tier;
    }
    return riskMap;
}

function validateTriggers(raw: unknown, appId: string, driver: AppDriver | undefined, push: PushIssue): void {
    if (!Array.isArray(raw)) {
        push('TRIGGER_INVALID', 'triggers', `${appId}.triggers 必须是数组`);
        return;
    }
    const triggerIds = new Set<string>();
    raw.forEach((trigger, index) => {
        const prefix = `triggers.${index}`;
        if (!isRecord(trigger)) {
            push('TRIGGER_INVALID', prefix, `${appId}.${prefix} 必须是对象`);
            return;
        }
        rejectUnknownKeys(
            trigger,
            [
                'id',
                'title',
                'description',
                'source',
                'eventTypes',
                'inputs',
                'match',
                'dedupeKey',
                'prompt',
                'targets',
                'limits',
                'verify',
                'filterSchemaVersion',
            ],
            appId,
            prefix,
            push
        );
        for (const key of ['id', 'title', 'source', 'eventTypes', 'dedupeKey', 'prompt', 'targets'] as const) {
            if (trigger[key] === undefined || trigger[key] === null || (typeof trigger[key] === 'string' && trigger[key] === '')) {
                push('MISSING_FIELD', `${prefix}.${key}`, missingFieldMessage(appId, `${prefix}.${key}`));
            }
        }
        const triggerId = isNonEmptyString(trigger.id) ? trigger.id : `${index}`;
        if (isNonEmptyString(trigger.id)) {
            if (!ID_RE.test(trigger.id)) {
                push('TRIGGER_INVALID', `${prefix}.id`, `${appId}.${prefix}.id 必须匹配 ${ID_RE.source}`);
            }
            if (triggerIds.has(trigger.id)) {
                push('TRIGGER_INVALID', `${prefix}.id`, `${appId}.triggers 含重复 id: ${trigger.id}`);
            }
            triggerIds.add(trigger.id);
        }
        if (typeof trigger.title === 'string' && (trigger.title.length < 1 || trigger.title.length > 40)) {
            push('TRIGGER_INVALID', `${prefix}.title`, `${appId}.${prefix}.title 必须为 1–40 字符`);
        }
        if (trigger.description !== undefined && (typeof trigger.description !== 'string' || trigger.description.length > 200)) {
            push('TRIGGER_INVALID', `${prefix}.description`, `${appId}.${prefix}.description 必须是 ≤200 字符的字符串`);
        }

        // source
        let sourceKind: AppTriggerSourceKind | undefined;
        if (trigger.source !== undefined && trigger.source !== null) {
            if (!isRecord(trigger.source)) {
                push('TRIGGER_INVALID', `${prefix}.source`, `${appId}.${prefix}.source 必须是对象`);
            } else {
                const kind = trigger.source.kind;
                if (!isNonEmptyString(kind) || !(APP_TRIGGER_SOURCE_KINDS as readonly string[]).includes(kind)) {
                    push('TRIGGER_INVALID', `${prefix}.source.kind`, `${appId}.${prefix}.source.kind 不是合法的触发源类型`);
                } else {
                    sourceKind = kind as AppTriggerSourceKind;
                    validateTriggerSource(trigger.source, sourceKind, appId, `${prefix}.source`, triggerId, driver, push);
                }
            }
        }

        // eventTypes
        if (trigger.eventTypes !== undefined && trigger.eventTypes !== null) {
            if (
                !Array.isArray(trigger.eventTypes) ||
                trigger.eventTypes.length < 1 ||
                trigger.eventTypes.length > 20 ||
                trigger.eventTypes.some(item => typeof item !== 'string' || !EVENT_TYPE_RE.test(item)) ||
                new Set(trigger.eventTypes).size !== trigger.eventTypes.length
            ) {
                push('TRIGGER_INVALID', `${prefix}.eventTypes`, `${appId}.${prefix}.eventTypes 必须是 1–20 个唯一事件名`);
            }
        }

        // inputs (filterSchema)
        const inputKeys = new Set<string>();
        if (trigger.inputs !== undefined) {
            if (!Array.isArray(trigger.inputs) || trigger.inputs.length > 12) {
                push('TRIGGER_INVALID', `${prefix}.inputs`, `${appId}.${prefix}.inputs 必须是不超过 12 项的数组`);
            } else {
                trigger.inputs.forEach((input, inputIndex) => {
                    const inputPrefix = `${prefix}.inputs.${inputIndex}`;
                    if (!isRecord(input)) {
                        push('TRIGGER_INVALID', inputPrefix, `${appId}.${inputPrefix} 必须是对象`);
                        return;
                    }
                    rejectUnknownKeys(
                        input,
                        ['key', 'label', 'type', 'required', 'default', 'choices', 'pattern', 'placeholder', 'help', 'min', 'max'],
                        appId,
                        inputPrefix,
                        push
                    );
                    for (const key of ['key', 'label', 'type'] as const) {
                        if (input[key] === undefined || input[key] === null) {
                            push('MISSING_FIELD', `${inputPrefix}.${key}`, missingFieldMessage(appId, `${inputPrefix}.${key}`));
                        }
                    }
                    if (isNonEmptyString(input.key)) {
                        if (!INPUT_KEY_RE.test(input.key)) {
                            push('TRIGGER_INVALID', `${inputPrefix}.key`, `${appId}.${inputPrefix}.key 必须匹配 ${INPUT_KEY_RE.source}`);
                        }
                        if (inputKeys.has(input.key)) {
                            push('TRIGGER_INVALID', `${inputPrefix}.key`, `${appId}.${prefix}.inputs 含重复 key: ${input.key}`);
                        }
                        inputKeys.add(input.key);
                    }
                    if (!(APP_TRIGGER_INPUT_TYPES as readonly string[]).includes(input.type as string)) {
                        push('TRIGGER_INVALID', `${inputPrefix}.type`, `${appId}.${inputPrefix}.type 必须是 ${APP_TRIGGER_INPUT_TYPES.join(' | ')}`);
                    }
                    if (typeof input.pattern === 'string') {
                        try {
                            new RegExp(input.pattern);
                        } catch {
                            push('TRIGGER_INVALID', `${inputPrefix}.pattern`, `${appId}.${inputPrefix}.pattern 不是合法正则`);
                        }
                    }
                    if (input.type === 'integer') {
                        if (typeof input.min !== 'number' || typeof input.max !== 'number' || input.min > input.max) {
                            push('TRIGGER_INVALID', inputPrefix, `${appId}.${inputPrefix}: integer 输入必须同时声明 min 与 max`);
                        }
                    }
                });
            }
        }

        // match
        if (trigger.match !== undefined) {
            const stats = { leaves: 0 };
            validateMatchNode(trigger.match, appId, `${prefix}.match`, inputKeys, 1, stats, push);
            if (stats.leaves > 20) {
                push('TRIGGER_INVALID', `${prefix}.match`, `${appId}.${prefix}.match 叶子节点超过 20 个`);
            }
        }

        // dedupeKey / prompt templates
        if (isNonEmptyString(trigger.dedupeKey)) {
            if (trigger.dedupeKey.length > 200) {
                push('TRIGGER_INVALID', `${prefix}.dedupeKey`, `${appId}.${prefix}.dedupeKey 超过 200 字符`);
            }
            validateTemplatePlaceholders(trigger.dedupeKey, appId, `${prefix}.dedupeKey`, inputKeys, push);
        }
        if (isNonEmptyString(trigger.prompt)) {
            if (trigger.prompt.length > 2000) {
                push('TRIGGER_INVALID', `${prefix}.prompt`, `${appId}.${prefix}.prompt 超过 2000 字符`);
            }
            validateTemplatePlaceholders(trigger.prompt, appId, `${prefix}.prompt`, inputKeys, push);
        }

        // targets
        if (trigger.targets !== undefined && trigger.targets !== null) {
            if (
                !Array.isArray(trigger.targets) ||
                trigger.targets.length < 1 ||
                trigger.targets.some(item => !(APP_TRIGGER_TARGETS as readonly string[]).includes(item as string)) ||
                new Set(trigger.targets).size !== trigger.targets.length
            ) {
                push('TRIGGER_INVALID', `${prefix}.targets`, `${appId}.${prefix}.targets 必须是 ${APP_TRIGGER_TARGETS.join(' | ')} 的非空子集`);
            }
        }

        if (trigger.limits !== undefined) {
            if (!isRecord(trigger.limits) || Object.values(trigger.limits).some(v => typeof v !== 'number' || !Number.isInteger(v) || v < 1)) {
                push('TRIGGER_INVALID', `${prefix}.limits`, `${appId}.${prefix}.limits 只能包含正整数上限`);
            }
        }

        if (trigger.filterSchemaVersion !== undefined && trigger.filterSchemaVersion !== 1) {
            push('TRIGGER_INVALID', `${prefix}.filterSchemaVersion`, `${appId}.${prefix}.filterSchemaVersion 固定为 1`);
        }

        // verify
        if (trigger.verify !== undefined && trigger.verify !== null) {
            if (sourceKind !== 'relay-webhook') {
                push('TRIGGER_INVALID', `${prefix}.verify`, `${appId}.${prefix}.verify 仅允许 relay-webhook 使用`);
            }
            if (!isRecord(trigger.verify)) {
                push('TRIGGER_INVALID', `${prefix}.verify`, `${appId}.${prefix}.verify 必须是对象`);
            } else {
                rejectUnknownKeys(trigger.verify, ['kind', 'header', 'toleranceSec', 'challengeResponse'], appId, `${prefix}.verify`, push);
                if (!(APP_TRIGGER_VERIFY_KINDS as readonly string[]).includes(trigger.verify.kind as string)) {
                    push('TRIGGER_INVALID', `${prefix}.verify.kind`, `${appId}.${prefix}.verify.kind 不是合法验签类型`);
                }
                if (trigger.verify.header !== undefined && (typeof trigger.verify.header !== 'string' || !HEADER_RE.test(trigger.verify.header))) {
                    push('TRIGGER_INVALID', `${prefix}.verify.header`, `${appId}.${prefix}.verify.header 不是合法头名`);
                }
                if (
                    trigger.verify.toleranceSec !== undefined &&
                    (typeof trigger.verify.toleranceSec !== 'number' ||
                        !Number.isInteger(trigger.verify.toleranceSec) ||
                        trigger.verify.toleranceSec < 60 ||
                        trigger.verify.toleranceSec > 600)
                ) {
                    push('TRIGGER_INVALID', `${prefix}.verify.toleranceSec`, `${appId}.${prefix}.verify.toleranceSec 必须在 60–600 之间`);
                }
                if (trigger.verify.challengeResponse !== undefined && typeof trigger.verify.challengeResponse !== 'boolean') {
                    push('TRIGGER_INVALID', `${prefix}.verify.challengeResponse`, `${appId}.${prefix}.verify.challengeResponse 必须是布尔值`);
                }
            }
        } else if (sourceKind === 'relay-webhook') {
            push('MISSING_FIELD', `${prefix}.verify`, missingFieldMessage(appId, `${prefix}.verify`));
        }
    });
}

function validateTriggerSource(
    source: JsonRecord,
    kind: AppTriggerSourceKind,
    appId: string,
    prefix: string,
    triggerId: string,
    driver: AppDriver | undefined,
    push: PushIssue
): void {
    if (driver !== undefined && !DRIVER_TRIGGER_SOURCE_KINDS[driver].includes(kind)) {
        push('TRIGGER_INVALID', `${prefix}.kind`, `trigger ${triggerId} 的来源 ${kind} 不适用于驱动 ${driver}: ${appId}.${prefix}.kind`);
    }

    if (kind === 'local-watch') {
        rejectUnknownKeys(source, ['kind', 'watcher', 'defaults'], appId, prefix, push);
        if (!isNonEmptyString(source.watcher) || !(APP_TRIGGER_WATCHERS as readonly string[]).includes(source.watcher)) {
            push('TRIGGER_INVALID', `${prefix}.watcher`, `${appId}.${prefix}.watcher 必须是 ${APP_TRIGGER_WATCHERS.join(' | ')}`);
        }
    } else if (kind === 'relay-webhook') {
        rejectUnknownKeys(source, ['kind', 'provider', 'defaults', 'syncChallenge'], appId, prefix, push);
        if (typeof source.provider !== 'string' || !APP_TRIGGER_PROVIDERS[kind].includes(source.provider)) {
            push('TRIGGER_INVALID', `${prefix}.provider`, `${appId}.${prefix}.provider 必须是 ${APP_TRIGGER_PROVIDERS[kind].join(' | ')}`);
        }
        if (source.syncChallenge !== undefined && typeof source.syncChallenge !== 'boolean') {
            push('TRIGGER_INVALID', `${prefix}.syncChallenge`, `${appId}.${prefix}.syncChallenge 必须是布尔值`);
        }
    } else {
        rejectUnknownKeys(source, ['kind', 'provider', 'defaults'], appId, prefix, push);
        if (typeof source.provider !== 'string' || !APP_TRIGGER_PROVIDERS[kind].includes(source.provider)) {
            push('TRIGGER_INVALID', `${prefix}.provider`, `${appId}.${prefix}.provider 必须是 ${APP_TRIGGER_PROVIDERS[kind].join(' | ')}`);
        }
    }

    if (source.defaults !== undefined && !isRecord(source.defaults)) {
        push('TRIGGER_INVALID', `${prefix}.defaults`, `${appId}.${prefix}.defaults 必须是对象`);
    }

    const expectedNamespace = APP_PROVIDER_NAMESPACE[appId];
    if (expectedNamespace && typeof source.provider === 'string') {
        if (kind === 'relay-webhook') {
            if (source.provider !== 'generic' && source.provider !== expectedNamespace) {
                push('TRIGGER_INVALID', `${prefix}.provider`, `${appId}.${prefix}.provider=${source.provider} 与 App ${appId} 不匹配`);
            }
        } else {
            const namespace = source.provider.split('.')[0];
            if (namespace !== expectedNamespace) {
                push('TRIGGER_INVALID', `${prefix}.provider`, `${appId}.${prefix}.provider=${source.provider} 与 App ${appId} 不匹配`);
            }
        }
    }
}

function validateMatchNode(
    node: unknown,
    appId: string,
    prefix: string,
    inputKeys: Set<string>,
    depth: number,
    stats: { leaves: number },
    push: PushIssue
): void {
    if (depth > 3) {
        push('TRIGGER_INVALID', prefix, `${appId}.${prefix}: match 递归深度超过 3`);
        return;
    }
    if (!isRecord(node)) {
        push('TRIGGER_INVALID', prefix, `${appId}.${prefix} 必须是对象`);
        return;
    }
    const isGroup = 'all' in node || 'any' in node;
    if (isGroup) {
        rejectUnknownKeys(node, ['all', 'any'], appId, prefix, push);
        for (const branch of ['all', 'any'] as const) {
            const children = node[branch];
            if (children === undefined) continue;
            if (!Array.isArray(children) || children.length < 1) {
                push('TRIGGER_INVALID', `${prefix}.${branch}`, `${appId}.${prefix}.${branch} 必须是非空数组`);
                continue;
            }
            children.forEach((child, index) => validateMatchNode(child, appId, `${prefix}.${branch}.${index}`, inputKeys, depth + 1, stats, push));
        }
        return;
    }

    if (!isNonEmptyString(node.field)) {
        push('MISSING_FIELD', `${prefix}.field`, missingFieldMessage(appId, `${prefix}.field`));
    } else if (!MATCH_FIELD_RE.test(node.field)) {
        push('TRIGGER_INVALID', `${prefix}.field`, `${appId}.${prefix}.field 必须匹配 ${MATCH_FIELD_RE.source}`);
    }
    if (!isNonEmptyString(node.op) || !(APP_TRIGGER_MATCH_OPS as readonly string[]).includes(node.op)) {
        push('TRIGGER_INVALID', `${prefix}.op`, `${appId}.${prefix}.op 必须是 ${APP_TRIGGER_MATCH_OPS.join(' | ')}`);
    }
    stats.leaves += 1;
    if ('value' in node) {
        scanInputPlaceholders(node.value, appId, `${prefix}.value`, inputKeys, push);
    }
}

function scanInputPlaceholders(value: unknown, appId: string, field: string, inputKeys: Set<string>, push: PushIssue): void {
    if (typeof value === 'string') {
        const re = /\{\{([^{}]*)\}\}/g;
        let match: RegExpExecArray | null;
        while ((match = re.exec(value)) !== null) {
            const token = match[1].trim();
            if (!token.startsWith('input.')) {
                push('TRIGGER_INVALID', field, `${appId}.${field} 的 match 只允许引用 {{input.<key>}}`);
                continue;
            }
            const key = token.slice('input.'.length);
            if (!inputKeys.has(key)) {
                push('TRIGGER_INVALID', field, `${appId}.${field} 引用了未声明的 input: ${key}`);
            }
        }
        return;
    }
    if (Array.isArray(value)) {
        for (const item of value) scanInputPlaceholders(item, appId, field, inputKeys, push);
    }
}

function validateTemplatePlaceholders(template: string, appId: string, field: string, inputKeys: Set<string>, push: PushIssue): void {
    const re = /\{\{([^{}]*)\}\}/g;
    let match: RegExpExecArray | null;
    while ((match = re.exec(template)) !== null) {
        const token = match[1].trim();
        const parts = token.split('.');
        if (parts.length !== 2) {
            push('TRIGGER_INVALID', field, `${appId}.${field} 含非法占位符 {{${token}}}`);
            continue;
        }
        const [scope, name] = parts;
        if (scope === 'input') {
            if (!inputKeys.has(name)) {
                push('TRIGGER_INVALID', field, `${appId}.${field} 引用了未声明的 input: ${name}`);
            }
        } else if (scope === 'event') {
            if (!SAFE_EVENT_FIELDS.includes(name)) {
                push('TRIGGER_INVALID', field, `${appId}.${field} 引用了禁止的自由文本投影 event.${name}`);
            }
        } else {
            push('TRIGGER_INVALID', field, `${appId}.${field} 含非法占位符 {{${token}}}`);
        }
    }
    const stripped = template.replace(/\{\{[^{}]*\}\}/g, '');
    if (stripped.includes('{{') || stripped.includes('}}')) {
        push('TRIGGER_INVALID', field, `${appId}.${field} 含未闭合的占位符`);
    }
}

function validateIntents(raw: unknown, appId: string, driver: AppDriver | undefined, riskMap: Record<string, AppRisk>, push: PushIssue): void {
    if (!Array.isArray(raw)) {
        push('INTENT_INVALID', 'intents', `${appId}.intents 必须是数组`);
        return;
    }
    if (raw.length > 0 && driver !== undefined && driver !== 'macos-cu') {
        push('INTENT_INVALID', 'intents', `${appId}.intents 仅允许 macos-cu 驱动声明`);
        return;
    }
    const intentIds = new Set<string>();
    raw.forEach((intent, index) => {
        const prefix = `intents.${index}`;
        if (!isRecord(intent)) {
            push('INTENT_INVALID', prefix, `${appId}.${prefix} 必须是对象`);
            return;
        }
        rejectUnknownKeys(intent, ['id', 'verb', 'urlTemplate', 'schemes', 'bundleId', 'params'], appId, prefix, push);
        for (const key of ['id', 'verb', 'urlTemplate', 'schemes', 'params'] as const) {
            if (intent[key] === undefined || intent[key] === null) {
                push('MISSING_FIELD', `${prefix}.${key}`, missingFieldMessage(appId, `${prefix}.${key}`));
            }
        }
        if (isNonEmptyString(intent.id)) {
            if (!ID_RE.test(intent.id)) {
                push('INTENT_INVALID', `${prefix}.id`, `${appId}.${prefix}.id 必须匹配 ${ID_RE.source}`);
            }
            if (intentIds.has(intent.id)) {
                push('INTENT_INVALID', `${prefix}.id`, `${appId}.intents 含重复 id: ${intent.id}`);
            }
            intentIds.add(intent.id);
        }
        if (isNonEmptyString(intent.verb)) {
            const risk = riskMap[intent.verb];
            if (risk === undefined) {
                push('INTENT_INVALID', `${prefix}.verb`, `${appId}.${prefix}.verb=${intent.verb} 未在 riskMap 中声明`);
            } else if (risk !== 'read') {
                push('INTENT_INVALID', `${prefix}.verb`, `${appId}.${prefix}.verb=${intent.verb} 只能绑定只读 verb，当前为 ${risk}`);
            }
        }
        if (intent.bundleId !== undefined && !isNonEmptyString(intent.bundleId)) {
            push('INTENT_INVALID', `${prefix}.bundleId`, `${appId}.${prefix}.bundleId 必须是非空字符串`);
        }

        const schemes: string[] = [];
        if (intent.schemes !== undefined && intent.schemes !== null) {
            if (!Array.isArray(intent.schemes) || intent.schemes.length < 1) {
                push('INTENT_INVALID', `${prefix}.schemes`, `${appId}.${prefix}.schemes 必须是非空白名单`);
            } else {
                for (const scheme of intent.schemes) {
                    if (typeof scheme !== 'string' || !SCHEME_RE.test(scheme)) {
                        push('INTENT_INVALID', `${prefix}.schemes`, `${appId}.${prefix}.schemes 含非法 scheme: ${JSON.stringify(scheme)}`);
                    } else if (!schemes.includes(scheme)) {
                        schemes.push(scheme);
                    }
                }
            }
        }

        const paramNames = new Set<string>();
        if (intent.params !== undefined && intent.params !== null) {
            if (!Array.isArray(intent.params)) {
                push('INTENT_INVALID', `${prefix}.params`, `${appId}.${prefix}.params 必须是参数白名单数组`);
            } else {
                intent.params.forEach((param, paramIndex) => {
                    const paramPrefix = `${prefix}.params.${paramIndex}`;
                    if (!isRecord(param)) {
                        push('INTENT_INVALID', paramPrefix, `${appId}.${paramPrefix} 必须是对象`);
                        return;
                    }
                    rejectUnknownKeys(param, ['name', 'required', 'pattern', 'maxLength', 'urlSafe'], appId, paramPrefix, push);
                    if (!isNonEmptyString(param.name)) {
                        push('MISSING_FIELD', `${paramPrefix}.name`, missingFieldMessage(appId, `${paramPrefix}.name`));
                    } else if (!PARAM_NAME_RE.test(param.name)) {
                        push('INTENT_INVALID', `${paramPrefix}.name`, `${appId}.${paramPrefix}.name 必须匹配 ${PARAM_NAME_RE.source}`);
                    } else {
                        if (paramNames.has(param.name)) {
                            push('INTENT_INVALID', `${paramPrefix}.name`, `${appId}.${prefix}.params 含重复参数: ${param.name}`);
                        }
                        paramNames.add(param.name);
                    }
                    if (param.urlSafe !== true) {
                        push('INTENT_INVALID', `${paramPrefix}.urlSafe`, `${appId}.${paramPrefix}: 参数必须 urlSafe 编码`);
                    }
                    if (param.required !== undefined && typeof param.required !== 'boolean') {
                        push('INTENT_INVALID', `${paramPrefix}.required`, `${appId}.${paramPrefix}.required 必须是布尔值`);
                    }
                    if (
                        param.maxLength !== undefined &&
                        (typeof param.maxLength !== 'number' || !Number.isInteger(param.maxLength) || param.maxLength < 1 || param.maxLength > 1024)
                    ) {
                        push('INTENT_INVALID', `${paramPrefix}.maxLength`, `${appId}.${paramPrefix}.maxLength 必须在 1–1024 之间`);
                    }
                    if (param.pattern !== undefined) {
                        if (typeof param.pattern !== 'string' || param.pattern.length > 200) {
                            push('INTENT_INVALID', `${paramPrefix}.pattern`, `${appId}.${paramPrefix}.pattern 必须是 ≤200 字符的正则`);
                        } else {
                            try {
                                new RegExp(param.pattern);
                            } catch {
                                push('INTENT_INVALID', `${paramPrefix}.pattern`, `${appId}.${paramPrefix}.pattern 不是合法正则`);
                            }
                        }
                    }
                });
            }
        }

        if (isNonEmptyString(intent.urlTemplate)) {
            if (intent.urlTemplate.length > 2048) {
                push('INTENT_INVALID', `${prefix}.urlTemplate`, `${appId}.${prefix}.urlTemplate 超过 2048 字符`);
            }
            const schemeMatch = URL_TEMPLATE_SCHEME_RE.exec(intent.urlTemplate);
            if (!schemeMatch) {
                push('INTENT_INVALID', `${prefix}.urlTemplate`, `Intent 模板必须以 <scheme>:// 开头: ${appId}.${prefix}.urlTemplate`);
            } else if (schemes.length > 0 && !schemes.includes(schemeMatch[1])) {
                push('INTENT_INVALID', `${prefix}.schemes`, `URL scheme 不在 CFBundleURLSchemes 白名单内: ${appId}.${prefix}.schemes 缺少 ${schemeMatch[1]}`);
            }
            const placeholders: string[] = [];
            const re = /\{([^{}]*)\}/g;
            let match: RegExpExecArray | null;
            while ((match = re.exec(intent.urlTemplate)) !== null) {
                placeholders.push(match[1]);
                if (!paramNames.has(match[1])) {
                    push('INTENT_INVALID', `${prefix}.urlTemplate`, `${appId}.${prefix}.urlTemplate 含未在白名单声明的参数 {${match[1]}}`);
                }
            }
            const stripped = intent.urlTemplate.replace(/\{[^{}]*\}/g, '');
            if (stripped.includes('{') || stripped.includes('}')) {
                push('INTENT_INVALID', `${prefix}.urlTemplate`, `${appId}.${prefix}.urlTemplate 含未闭合的参数占位符`);
            }
            for (const name of paramNames) {
                if (!placeholders.includes(name)) {
                    push('INTENT_INVALID', `${prefix}.params`, `${appId}.${prefix}.params 声明了 {${name}} 但 urlTemplate 未使用`);
                }
            }
        }
    });
}

/** The scopes M1 connect is allowed to ask for: `readScopes` only, never `writeScopes`. */
export function m1ConnectScopes(manifest: AppManifest): string[] {
    return manifest.auth.readScopes.filter(scope => !FORBIDDEN_SCOPES.includes(scope));
}

/** Rejects any requested scope that is a write scope, unknown, or forbidden (M1 read path). */
export function validateM1ScopeRequest(manifest: AppManifest, requested: readonly string[]): ManifestIssue[] {
    const issues: ManifestIssue[] = [];
    const readScopes = new Set(manifest.auth.readScopes);
    const writeScopes = new Set(manifest.auth.writeScopes);
    for (const scope of requested) {
        if (FORBIDDEN_SCOPES.includes(scope)) {
            issues.push({
                code: 'SCOPE_FORBIDDEN',
                field: 'auth.readScopes',
                message: `禁止的 scope: ${manifest.id} 的 M1 读路径不得请求 ${scope}`,
            });
            continue;
        }
        if (writeScopes.has(scope)) {
            issues.push({
                code: 'SCOPE_OVERLAP',
                field: 'auth.readScopes',
                message: `写 scope 混入 M1 读路径: ${manifest.id} 的 ${scope} 属于 writeScopes`,
            });
            continue;
        }
        if (!readScopes.has(scope)) {
            issues.push({
                code: 'SCOPE_INVALID',
                field: 'auth.readScopes',
                message: `未声明的 scope: ${manifest.id} 的 readScopes 不包含 ${scope}`,
            });
        }
    }
    return issues;
}

/** Undeclared verbs fail closed as `commit`. */
export function classifyAppVerb(manifest: AppManifest, verb: string): AppRisk {
    return manifest.riskMap[verb] ?? DEFAULT_APP_RISK;
}

/** M1 gateway rule: only declared `read` verbs pass; draft/commit/undeclared are rejected. */
export function isM1CallAllowed(manifest: AppManifest, verb: string): boolean {
    return classifyAppVerb(manifest, verb) === 'read';
}

export class AppIntentError extends Error {
    constructor(message: string) {
        super(message);
        this.name = 'AppIntentError';
    }
}

/** RFC 3986 component encoding that also escapes `!'()*` left bare by encodeURIComponent. */
export function urlSafeEncode(value: string): string {
    return encodeURIComponent(value).replace(/[!'()*]/g, ch => `%${ch.charCodeAt(0).toString(16).toUpperCase()}`);
}

/**
 * Expand a macos-cu URL intent. Every value is `urlSafe` encoded, unknown or
 * missing parameters are rejected, and the expanded scheme must stay inside
 * the declared CFBundleURLSchemes allowlist.
 */
export function expandAppIntentUrl(manifest: AppManifest, intentId: string, values: Record<string, string | number>): string {
    const intent = (manifest.intents ?? []).find(item => item.id === intentId);
    if (!intent) throw new AppIntentError(`未知的 URL Intent: ${manifest.id}.${intentId}`);
    const declared = new Set(intent.params.map(param => param.name));
    for (const key of Object.keys(values)) {
        if (!declared.has(key)) throw new AppIntentError(`Intent ${intentId} 不接受参数 ${key}`);
    }

    let expanded = intent.urlTemplate;
    for (const param of intent.params) {
        const raw = values[param.name];
        if (raw === undefined || raw === null || raw === '') {
            if (param.required) throw new AppIntentError(`Intent ${intentId} 缺少必填参数 ${param.name}`);
            expanded = expanded.split(`{${param.name}}`).join('');
            continue;
        }
        const value = String(raw);
        if (param.maxLength !== undefined && value.length > param.maxLength) {
            throw new AppIntentError(`Intent ${intentId} 参数 ${param.name} 超过 ${param.maxLength} 字符`);
        }
        if (param.pattern !== undefined && !new RegExp(param.pattern).test(value)) {
            throw new AppIntentError(`Intent ${intentId} 参数 ${param.name} 不匹配白名单模式`);
        }
        expanded = expanded.split(`{${param.name}}`).join(urlSafeEncode(value));
    }

    const schemeMatch = URL_TEMPLATE_SCHEME_RE.exec(expanded);
    if (!schemeMatch || !intent.schemes.includes(schemeMatch[1])) {
        throw new AppIntentError(`Intent ${intentId} 的 scheme 不在 CFBundleURLSchemes 白名单内`);
    }
    return expanded;
}
