import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { importCodexPlugin, importGeminiExtension } from './importers';
import { validateAppManifest } from './app-manifest';

function fixture(name: string): unknown {
    return JSON.parse(readFileSync(new URL(`./__fixtures__/${name}`, import.meta.url), 'utf8')) as unknown;
}

describe('importGeminiExtension', () => {
    it('maps an HTTP MCP server to oauth-mcp and drops iframe widgets + header secrets', () => {
        const result = importGeminiExtension(fixture('gemini-acme-url.json'));
        expect(result.ok).toBe(true);
        expect(result.issues).toEqual([]);
        expect(result.manifest).toMatchObject({
            schemaVersion: 1,
            id: 'acme-docs',
            name: 'acme-docs',
            description: 'Search Acme Docs.',
            icon: 'assets/logo.svg',
            group: 'cloud',
            driver: 'oauth-mcp',
            endpoint: { kind: 'remote-mcp', url: 'https://mcp.acme.test/mcp' },
            auth: { kind: 'oauth', readScopes: [], writeScopes: [], pkce: 'S256' },
            riskMap: {},
        });
        expect(result.dropped).toContain('widget');
        const serialized = JSON.stringify(result.manifest);
        expect(serialized).not.toContain('iframe');
        expect(serialized).not.toContain('Bearer');
        expect(serialized).not.toContain('ACME_TOKEN');
        expect(validateAppManifest(result.manifest).ok).toBe(true);
    });

    it('maps a stdio command server to stdio-mcp and keeps env names only', () => {
        const result = importGeminiExtension(fixture('gemini-acme-stdio.json'));
        expect(result.ok).toBe(true);
        expect(result.manifest).toMatchObject({
            id: 'acme-local',
            group: 'local',
            driver: 'stdio-mcp',
            endpoint: { kind: 'stdio-mcp', command: 'npx', args: ['-y', '@acme/mcp'], env: ['ACME_TOKEN'] },
            auth: { kind: 'local', readScopes: [], writeScopes: [], tcc: [] },
        });
        const serialized = JSON.stringify(result.manifest);
        expect(serialized).not.toContain('secret-value-should-not-leak');
        expect(serialized).not.toContain('notAnEnv');
    });

    it('rejects mixed remote + stdio servers as a driver conflict', () => {
        const result = importGeminiExtension({
            name: 'acme-mixed',
            mcpServers: {
                remote: { url: 'https://mcp.acme.test/mcp' },
                local: { command: 'npx' },
            },
        });
        expect(result.ok).toBe(false);
        expect(result.issues.map(issue => issue.message)).toContain('驱动声明冲突: acme-mixed 同时声明 oauth-mcp 与 stdio-mcp');
    });

    it('reports a missing driver instead of falling back', () => {
        const result = importGeminiExtension({ name: 'agy-fast', description: 'skills only' });
        expect(result.ok).toBe(false);
        expect(result.issues.some(issue => issue.code === 'INVALID_DRIVER')).toBe(true);
        expect(result.manifest.driver).toBeUndefined();
    });

    it('rejects non-object input', () => {
        const result = importGeminiExtension('nope');
        expect(result.ok).toBe(false);
        expect(result.issues[0].code).toBe('INVALID_TYPE');
    });
});

describe('importCodexPlugin', () => {
    it('maps a connector plugin to oauth-mcp metadata and reports the missing endpoint', () => {
        const result = importCodexPlugin(fixture('codex-github.plugin.json'), { appJson: fixture('codex-github.app.json') });
        expect(result.connectorId).toBe('connector_76869538009648d5b282a4bb21c3d157');
        expect(result.manifest).toMatchObject({
            schemaVersion: 1,
            id: 'github',
            name: 'GitHub',
            description: 'Triage PRs, issues, CI, and publish flows',
            icon: './assets/github-small.svg',
            group: 'cloud',
            driver: 'oauth-mcp',
            auth: { kind: 'oauth', readScopes: [], writeScopes: [], pkce: 'S256' },
            riskMap: {},
        });
        expect(result.dropped).toContain('interface.screenshots');
        expect(result.ok).toBe(false);
        expect(result.issues.map(issue => issue.message)).toContain('应用包声明缺失必需字段: github.endpoint');
    });

    it('drops iframe widget fields (visualize / widget) and keeps only metadata', () => {
        const result = importCodexPlugin({
            name: 'visualize',
            description: 'Create interactive visuals.',
            interface: {
                displayName: 'Visualize',
                shortDescription: 'Create interactive visuals',
                composerIcon: './assets/visualize.svg',
                capabilities: ['Interactive', 'Read'],
                visualize: { type: 'iframe', url: 'https://example.test/visualize' },
            },
            widget: { type: 'iframe', url: 'https://example.test/widget' },
            skills: './skills/',
        });
        expect(result.dropped).toEqual(expect.arrayContaining(['interface.visualize', 'widget']));
        const serialized = JSON.stringify(result.manifest);
        expect(serialized).not.toContain('iframe');
        expect(serialized).not.toContain('widget');
        expect(serialized).not.toContain('example.test');
        expect(result.manifest.name).toBe('Visualize');
        expect(result.manifest.icon).toBe('./assets/visualize.svg');
        expect(result.ok).toBe(false);
    });

    it('imports a Codex plugin that declares its own remote MCP server', () => {
        const result = importCodexPlugin({
            name: 'linear-codex',
            interface: { displayName: 'Linear', shortDescription: 'Track issues', composerIcon: './icon.svg' },
            mcpServers: {
                linear: { url: 'https://mcp.linear.app/mcp', headers: { Authorization: 'Bearer secret' } },
            },
        });
        expect(result.ok).toBe(true);
        expect(result.manifest.driver).toBe('oauth-mcp');
        expect(result.manifest.endpoint).toEqual({ kind: 'remote-mcp', url: 'https://mcp.linear.app/mcp' });
        expect(JSON.stringify(result.manifest)).not.toContain('Bearer');
    });

    it('rejects a connector plugin that also ships a stdio server', () => {
        const result = importCodexPlugin(
            {
                name: 'github',
                interface: { displayName: 'GitHub' },
                mcpServers: { local: { command: 'npx', args: ['-y', '@acme/github-mcp'] } },
            },
            { appJson: fixture('codex-github.app.json') }
        );
        expect(result.ok).toBe(false);
        expect(result.issues.map(issue => issue.message)).toContain('驱动声明冲突: github 同时声明 oauth-mcp 与 stdio-mcp');
    });

    it('rejects non-object input', () => {
        const result = importCodexPlugin(42);
        expect(result.ok).toBe(false);
        expect(result.issues[0].code).toBe('INVALID_TYPE');
    });
});
