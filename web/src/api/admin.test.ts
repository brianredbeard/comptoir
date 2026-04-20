import { describe, it, expect } from 'vitest';
import { adminApi } from './admin';

describe('Admin API', () => {
  describe('listProviders', () => {
    it('returns providers array', async () => {
      const providers = await adminApi.listProviders();

      expect(providers).toHaveLength(1);
      expect(providers[0].name).toBe('OpenAI Production');
      expect(providers[0].type).toBe('openai');
    });
  });

  describe('createProvider', () => {
    it('creates provider', async () => {
      const provider = await adminApi.createProvider({
        name: 'Test',
        type: 'openai',
      });

      expect(provider.id).toBe('new-prov-id');
    });
  });

  describe('testProvider', () => {
    it('tests provider connection', async () => {
      const result = await adminApi.testProvider('openai', { api_key: 'test' });

      expect(result.success).toBe(true);
    });
  });

  describe('listUsers', () => {
    it('returns users array', async () => {
      const users = await adminApi.listUsers();

      expect(users).toHaveLength(1);
      expect(users[0].email).toBe('alice@example.com');
    });
  });

  describe('listProviderModels', () => {
    it('returns models for provider', async () => {
      const models = await adminApi.listProviderModels('prov-1');

      expect(models).toHaveLength(1);
      expect(models[0].model_id).toBe('gpt-4');
    });
  });
});
