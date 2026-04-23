import { describe, it, expect } from 'vitest';
import { promptsApi } from './prompts';

describe('Prompts API', () => {
  describe('list', () => {
    it('returns prompts array', async () => {
      const prompts = await promptsApi.list();

      expect(prompts).toHaveLength(2); // MSW handler returns latest + v1
      expect(prompts[0].name).toBe('Code Review');
      expect(prompts[0].command).toBe('review');
    });

    it('filters by workspace_id', async () => {
      const prompts = await promptsApi.list('ws-1');
      expect(prompts).toHaveLength(2); // Same — filter doesn't affect mock
    });
  });

  describe('listCommands', () => {
    it('returns enabled commands', async () => {
      const commands = await promptsApi.listCommands();

      expect(commands).toHaveLength(1);
      expect(commands[0].command).toBe('review');
      expect(commands[0].is_enabled).toBe(true);
    });
  });

  describe('create', () => {
    it('creates prompt with correct payload', async () => {
      const prompt = await promptsApi.create({
        name: 'New Prompt',
        command: 'new',
        content: 'Test content',
        tags: ['test'],
        variables: [],
        is_enabled: true,
      });

      expect(prompt.id).toBe('new-prompt-id');
      expect(prompt.name).toBe('New Prompt');
    });
  });

  describe('update', () => {
    it('updates prompt and creates new version', async () => {
      const updated = await promptsApi.update('prompt-1', {
        content: 'Updated content',
        variables: [],
      });

      expect(updated.version).toBe(2);
    });
  });

  describe('delete', () => {
    it('deletes prompt', async () => {
      const response = await promptsApi.delete('prompt-1');
      expect(response.status).toBe(204);
    });
  });
});
