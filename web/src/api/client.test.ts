import { describe, it, expect } from 'vitest';
import { http, HttpResponse } from 'msw';
import { server } from '../test/mocks/server';
import { api } from './client';

describe('API Client', () => {
  describe('getMe', () => {
    it('fetches authenticated user', async () => {
      const user = await api.getMe();

      expect(user).toEqual({
        id: '123e4567-e89b-12d3-a456-426614174000',
        email: 'alice@example.com',
        display_name: 'Alice Engineer',
        groups: ['engineering'],
      });
    });

    it('throws error on 401', async () => {
      server.use(
        http.get('/api/v1/auth/me', () => {
          return HttpResponse.json(
            { error: { code: 'UNAUTHORIZED', message: 'Not authenticated' } },
            { status: 401 }
          );
        })
      );

      await expect(api.getMe()).rejects.toThrow('Not authenticated');
    });
  });

  describe('listConversations', () => {
    it('returns conversations array', async () => {
      const conversations = await api.listConversations();

      expect(conversations).toHaveLength(1);
      expect(conversations[0].title).toBe('Test Chat');
    });

    it('returns empty array when null', async () => {
      server.use(
        http.get('/api/v1/conversations', () => {
          return HttpResponse.json({ conversations: null });
        })
      );

      const conversations = await api.listConversations();
      expect(conversations).toEqual([]);
    });
  });

  describe('createConversation', () => {
    it('creates conversation with correct payload', async () => {
      const conv = await api.createConversation({
        title: 'New Chat',
        model_id: 'gpt-4',
        system_prompt: 'You are helpful',
      });

      expect(conv.id).toBe('new-conv-id');
      expect(conv.title).toBe('New Chat');
      expect(conv.model_id).toBe('gpt-4');
    });
  });

  describe('deleteConversation', () => {
    it('deletes conversation', async () => {
      const response = await api.deleteConversation('conv-1');
      expect(response.status).toBe(204);
    });
  });

  describe('listMessages', () => {
    it('returns messages array', async () => {
      const messages = await api.listMessages('conv-1');

      expect(messages).toHaveLength(1);
      expect(messages[0].content).toBe('Hello');
    });

    it('returns empty array when null', async () => {
      server.use(
        http.get('/api/v1/conversations/:id/messages', () => {
          return HttpResponse.json({ messages: null });
        })
      );

      const messages = await api.listMessages('conv-1');
      expect(messages).toEqual([]);
    });
  });

  describe('sendMessage', () => {
    it('sends message with correct payload', async () => {
      const message = await api.sendMessage('conv-1', 'Hello world');

      expect(message.content).toBe('Hello world');
      expect(message.role).toBe('user');
    });
  });

  describe('error handling', () => {
    it('throws on 500 error', async () => {
      server.use(
        http.get('/api/v1/conversations', () => {
          return HttpResponse.json(
            { error: { code: 'INTERNAL', message: 'Server error' } },
            { status: 500 }
          );
        })
      );

      await expect(api.listConversations()).rejects.toThrow('Server error');
    });

    it('handles malformed error response', async () => {
      server.use(
        http.get('/api/v1/conversations', () => {
          return new HttpResponse('Internal Server Error', { status: 500 });
        })
      );

      await expect(api.listConversations()).rejects.toThrow();
    });
  });
});
