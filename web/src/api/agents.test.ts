import { describe, it, expect } from 'vitest';
import { agentsApi } from './agents';

describe('Agents API', () => {
  describe('listBlueprints', () => {
    it('returns blueprints array', async () => {
      const blueprints = await agentsApi.listBlueprints('ws-1');

      expect(blueprints).toHaveLength(1);
      expect(blueprints[0].slug).toBe('test-agent');
    });
  });

  describe('createBlueprint', () => {
    it('creates blueprint', async () => {
      const blueprint = await agentsApi.createBlueprint('ws-1', {
        name: 'Test Agent',
        slug: 'test-agent',
        description: 'A test',
      });

      expect(blueprint.id).toBe('bp-1');
      expect(blueprint.slug).toBe('test-agent');
    });
  });

  describe('createVersion', () => {
    it('creates version and publishes blueprint', async () => {
      const version = await agentsApi.createVersion('ws-1', 'bp-1', {
        version: '1.0.0',
        manifest: { instructions: 'Test' },
      });

      expect(version.id).toBe('v-1');
      expect(version.version).toBe('1.0.0');
    });
  });

  describe('listInstalls', () => {
    it('returns installs array', async () => {
      const installs = await agentsApi.listInstalls('ws-1');

      expect(installs).toHaveLength(1);
      expect(installs[0].display_name).toBe('My Agent');
    });
  });

  describe('createInstall', () => {
    it('creates install', async () => {
      const install = await agentsApi.createInstall('ws-2', {
        blueprint_id: 'bp-1',
        blueprint_version_id: 'v-1',
        display_name: 'Installed Agent',
      });

      expect(install.id).toBe('install-1');
      expect(install.display_name).toBe('Installed Agent');
    });
  });

  describe('repinInstall', () => {
    it('updates install version', async () => {
      const install = await agentsApi.repinInstall('ws-1', 'install-1', 'v-2');

      expect(install.blueprint_version_id).toBe('v-2');
    });
  });
});
