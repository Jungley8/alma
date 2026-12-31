/**
 * Importers: Codex `.codex-plugin/plugin.json` (+ optional `.app.json`) and
 * Gemini `gemini-extension.json` → Alma `app.json` metadata.
 *
 * Only metadata is carried over. Iframe-style widgets (`visualize`, `widget`,
 * `widgets`, `iframe`, `ui`, `screenshots`) are dropped and listed in
 * `dropped`; MCP server env values are never copied (only names are kept).
 * The mapped draft is validated with the same `validateAppManifest` rules as
 * bundled apps, so an imported app with no resolvable driver or endpoint is
 * reported (`ok: false`) instead of silently falling back.
 */
import { validateAppManifest, type AppDriver, type AppManifest, type ManifestIssue } from './app-manifest';

export interface AppImportResult {
    /** True when the mapped draft passes `validateAppManifest`. */
    ok: boolean;
    /** Best-effort mapped manifest (inspect `issues` before using it). */
    manifest: AppManifest;
    issues: ManifestIssue[];
    /** Paths of dropped iframe/widget fields, e.g. `interface.visualize`. */
    dropped: string[];
    /** Codex `.app.json` connector id when one was declared. */
    connectorId?: string;
}

export interface CodexImportOptions {
    /** Parsed `.app.json` / `apps` map placed next to `.codex-plugin/plugin.json`. */
    appJson?: unknown;
}

const DROPPED_KEYS = new Set(['visualize', 'widget', 'widgets', 'iframe', 'ui', 'screenshots']);
const ENV_NAME_RE = /^[A-Z][A-Z0-9_]*$/;
const ID_MAX = 63;

type JsonRecord = Record<string, unknown>;

const isRecord = (value: unknown): value is JsonRecord => typeof value === 'object' && value !== null && !Array.isArray(value);
const isStringArray = (value: unknown): value is string[] => Array.isArray(value) && value.every(item => typeof item === 'string');
const firstString = (...values: unknown[]): string | undefined => {
    for (const value of values) {
        if (typeof value === 'string' && value.trim().length > 0) return value.trim();
    }
    return undefined;
};

function slugify(value: string): string {
    const slug = value
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-+|-+$/g, '')
        .slice(0, ID_MAX);
    if (slug.length >= 2) return slug;
    return `${slug || 'app'}0`;
}

function collectDropped(value: unknown, path: string, out: string[]): void {
    if (Array.isArray(value)) {
        value.forEach((item, index) => collectDropped(item, `${path}[${index}]`, out));
        return;
    }
    if (!isRecord(value)) return;
    for (const [key, child] of Object.entries(value)) {
        const childPath = path ? `${path}.${key}` : key;
        if (DROPPED_KEYS.has(key)) {
            out.push(childPath);
            continue;
        }
        collectDropped(child, childPath, out);
    }
}

interface StdioServer {
    command: string;
    args?: string[];
    env?: string[];
}

interface McpServers {
    remoteUrls: string[];
    stdio: StdioServer[];
}

function collectMcpServers(raw: unknown): McpServers {
    const remoteUrls: string[] = [];
    const stdio: StdioServer[] = [];
    if (!isRecord(raw)) return { remoteUrls, stdio };
    for (const entry of Object.values(raw)) {
        if (!isRecord(entry)) continue;
        const url = firstString(entry.url, entry.httpUrl, entry.serverUrl);
        if (url) remoteUrls.push(url);
        const command = firstString(entry.command);
        if (command) {
            const server: StdioServer = { command };
            if (isStringArray(entry.args) && entry.args.length > 0) server.args = [...entry.args];
            if (isRecord(entry.env)) {
                const names = Object.keys(entry.env).filter(key => ENV_NAME_RE.test(key));
                if (names.length > 0) server.env = names;
            }
            stdio.push(server);
        }
    }
    return { remoteUrls, stdio };
}

interface DriverResolution {
    driver?: AppDriver;
    endpoint?: Record<string, unknown>;
    issues: ManifestIssue[];
}

function resolveMcpDriver(id: string, servers: McpServers, hasConnector: boolean): DriverResolution {
    const issues: ManifestIssue[] = [];
    const wantsRemote = hasConnector || servers.remoteUrls.length > 0;
    const wantsStdio = servers.stdio.length > 0;

    if (wantsRemote && wantsStdio) {
        issues.push({
            code: 'DRIVER_CONFLICT',
            field: 'driver',
            message: `驱动声明冲突: ${id} 同时声明 oauth-mcp 与 stdio-mcp`,
        });
        return { driver: 'oauth-mcp', issues };
    }
    if (wantsRemote) {
        const url = servers.remoteUrls[0];
        return {
            driver: 'oauth-mcp',
            endpoint: url ? { kind: 'remote-mcp', url } : undefined,
            issues,
        };
    }
    if (wantsStdio) {
        const server = servers.stdio[0];
        const endpoint: Record<string, unknown> = { kind: 'stdio-mcp', command: server.command };
        if (server.args) endpoint.args = server.args;
        if (server.env) endpoint.env = server.env;
        return { driver: 'stdio-mcp', endpoint, issues };
    }
    issues.push({
        code: 'INVALID_DRIVER',
        field: 'driver',
        message: `驱动声明非法: ${id}.driver（导入源未声明 MCP 端点或连接器）`,
    });
    return { issues };
}

function buildAuth(driver: AppDriver | undefined): Record<string, unknown> {
    if (driver === 'oauth-mcp') {
        return { kind: 'oauth', readScopes: [], writeScopes: [], pkce: 'S256' };
    }
    return { kind: 'local', readScopes: [], writeScopes: [], tcc: [] };
}

function buildResult(draft: Record<string, unknown>, resolutionIssues: ManifestIssue[], dropped: string[], connectorId?: string): AppImportResult {
    const validation = validateAppManifest(draft);
    const issues = [...resolutionIssues, ...validation.issues];
    const result: AppImportResult = {
        ok: issues.length === 0,
        manifest: draft as unknown as AppManifest,
        issues,
        dropped,
    };
    if (connectorId) result.connectorId = connectorId;
    return result;
}

/** Map a Codex plugin (`.codex-plugin/plugin.json` and optional `.app.json`) to an Alma app manifest draft. */
export function importCodexPlugin(plugin: unknown, options: CodexImportOptions = {}): AppImportResult {
    if (!isRecord(plugin)) {
        const draft: Record<string, unknown> = { schemaVersion: 1, id: 'unknown-plugin' };
        return buildResult(draft, [{ code: 'INVALID_TYPE', field: '$', message: 'codex plugin.json 必须是 JSON 对象' }], []);
    }
    const dropped: string[] = [];
    collectDropped(plugin, '', dropped);
    collectDropped(options.appJson, 'apps', dropped);

    const rawName = firstString(plugin.name) ?? 'codex-plugin';
    const id = slugify(rawName);
    const iface = isRecord(plugin.interface) ? plugin.interface : {};
    const name = firstString(iface.displayName, plugin.name) ?? id;
    const description = firstString(iface.shortDescription, iface.description, plugin.description);
    const icon = firstString(iface.composerIcon, iface.logo) ?? 'sf:app';
    const group = 'cloud';

    let connectorId: string | undefined;
    if (isRecord(options.appJson) && isRecord(options.appJson.apps)) {
        const apps = options.appJson.apps;
        const named = isRecord(apps[rawName]) ? (apps[rawName] as JsonRecord) : undefined;
        const first = named ?? (Object.values(apps).find(isRecord) as JsonRecord | undefined);
        connectorId = firstString(first?.id);
    }

    const servers = collectMcpServers(plugin.mcpServers);
    const resolution = resolveMcpDriver(id, servers, connectorId !== undefined);
    if (resolution.driver && resolution.driver !== 'oauth-mcp' && connectorId) {
        resolution.issues.push({
            code: 'DRIVER_CONFLICT',
            field: 'driver',
            message: `驱动声明冲突: ${id} 同时声明 oauth-mcp 与 ${resolution.driver}`,
        });
    }

    const draft: Record<string, unknown> = {
        schemaVersion: 1,
        id,
        name: name.slice(0, 60),
        icon: icon.slice(0, 120),
        group,
        auth: buildAuth(resolution.driver),
        riskMap: {},
    };
    if (description) draft.description = description.slice(0, 200);
    if (resolution.driver) draft.driver = resolution.driver;
    if (resolution.endpoint) draft.endpoint = resolution.endpoint;

    return buildResult(draft, resolution.issues, dropped, connectorId);
}

/** Map a Gemini extension (`gemini-extension.json`) to an Alma app manifest draft. */
export function importGeminiExtension(extension: unknown): AppImportResult {
    if (!isRecord(extension)) {
        const draft: Record<string, unknown> = { schemaVersion: 1, id: 'unknown-extension' };
        return buildResult(draft, [{ code: 'INVALID_TYPE', field: '$', message: 'gemini-extension.json 必须是 JSON 对象' }], []);
    }
    const dropped: string[] = [];
    collectDropped(extension, '', dropped);

    const rawName = firstString(extension.name) ?? 'gemini-extension';
    const id = slugify(rawName);
    const name = firstString(extension.displayName, extension.name) ?? id;
    const description = firstString(extension.description);
    const icon = firstString(extension.logo) ?? 'sf:app';

    const servers = collectMcpServers(extension.mcpServers);
    const resolution = resolveMcpDriver(id, servers, false);

    const draft: Record<string, unknown> = {
        schemaVersion: 1,
        id,
        name: name.slice(0, 60),
        icon: icon.slice(0, 120),
        group: resolution.driver === 'stdio-mcp' ? 'local' : 'cloud',
        auth: buildAuth(resolution.driver),
        riskMap: {},
    };
    if (description) draft.description = description.slice(0, 200);
    if (resolution.driver) draft.driver = resolution.driver;
    if (resolution.endpoint) draft.endpoint = resolution.endpoint;

    return buildResult(draft, resolution.issues, dropped);
}
