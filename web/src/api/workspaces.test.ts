import { describe, it, expect } from 'vitest';
import { workspacesApi } from './workspaces';

describe('Workspaces API', () => {
  describe('list', () => {
    it('returns workspaces array', async () => {
      const workspaces = await workspacesApi.list();

      expect(workspaces).toHaveLength(1);
      expect(workspaces[0].name).toBe('Engineering');
    });
  });

  describe('create', () => {
    it('creates workspace', async () => {
      const workspace = await workspacesApi.create({
        name: 'New Workspace',
        description: 'Test',
      });

      expect(workspace.id).toBe('new-ws-id');
      expect(workspace.name).toBe('New Workspace');
    });
  });

  describe('listMembers', () => {
    it('returns members for workspace', async () => {
      const members = await workspacesApi.listMembers('ws-1');

      expect(members).toHaveLength(1);
      expect(members[0].email).toBe('alice@example.com');
      expect(members[0].role).toBe('owner');
    });
  });

  describe('searchUsers', () => {
    it('searches users by email', async () => {
      const users = await workspacesApi.searchUsers('bob@example.com');

      expect(users).toHaveLength(1);
      expect(users[0].email).toBe('bob@example.com');
    });
  });

  describe('addMember', () => {
    it('adds member to workspace', async () => {
      const response = await workspacesApi.addMember('ws-1', 'user-2', 'editor');
      expect(response.status).toBe(201);
    });
  });

  describe('removeMember', () => {
    it('removes member from workspace', async () => {
      const response = await workspacesApi.removeMember('ws-1', 'user-2');
      expect(response.status).toBe(204);
    });
  });
});
