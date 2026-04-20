import { describe, it, expect } from 'vitest';
import { tokensApi } from './tokens';

describe('Tokens API', () => {
  describe('list', () => {
    it('returns PAT list', async () => {
      const tokens = await tokensApi.list();

      expect(tokens).toHaveLength(1);
      expect(tokens[0].name).toBe('CI Token');
    });
  });

  describe('create', () => {
    it('creates PAT and returns token value', async () => {
      const result = await tokensApi.create({
        name: 'Test Token',
        scopes: ['read', 'write'],
      });

      expect(result.id).toBe('new-token-id');
      expect(result.token).toBe('pat_secret_token_value');
    });
  });

  describe('revoke', () => {
    it('revokes PAT', async () => {
      const response = await tokensApi.revoke('token-1');
      expect(response.status).toBe(204);
    });
  });
});
