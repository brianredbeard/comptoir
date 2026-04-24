import { http, HttpResponse } from 'msw';

const BASE = '/api/v1';

export const handlers = [
  // Capabilities
  http.get(`${BASE}/capabilities`, () => {
    return HttpResponse.json({
      Conversations: true,
      Prompts: true,
      Workspace: true,
      Sharing: true,
      PATs: true,
      Settings: true,
      Collaboration: true,
      Admin: true,
      Documents: true,
      RAG: true,
      MCPGovernance: true,
      UsageAnalytics: true,
      Moderation: true,
    });
  }),

  // MCP endpoints
  http.get(`${BASE}/mcp/servers`, () => {
    return HttpResponse.json({ servers: [] });
  }),

  http.get(`${BASE}/mcp/config/allowed-hosts`, () => {
    return HttpResponse.json({ env_hosts: [], dynamic_hosts: [] });
  }),

  http.get(`${BASE}/mcp/tools`, () => {
    return HttpResponse.json({
      tools: [
        { name: 'search_files', description: 'Search repository files', server_name: 'forgejo' },
        { name: 'create_issue', description: 'Create a new issue', server_name: 'forgejo' },
      ],
    });
  }),

  // Admin moderation
  http.get(`${BASE}/admin/moderation/deleted`, () => {
    return HttpResponse.json({
      messages: [
        {
          id: 'msg-1',
          conversation_id: 'conv-1',
          conversation_title: 'Test Chat',
          user_email: 'test@example.com',
          model_id: 'gpt-4',
          content: 'Test message content',
          deleted_at: '2026-04-23T00:00:00Z',
        },
      ],
      total: 1,
    });
  }),

  // Auth endpoints
  http.get(`${BASE}/auth/me`, () => {
    return HttpResponse.json({
      id: '123e4567-e89b-12d3-a456-426614174000',
      email: 'alice@example.com',
      display_name: 'Alice Engineer',
      groups: ['engineering'],
    });
  }),

  // Conversations
  http.get(`${BASE}/conversations`, () => {
    return HttpResponse.json({
      conversations: [
        {
          id: 'conv-1',
          title: 'Test Chat',
          model_id: 'default',
          created_at: '2026-04-18T00:00:00Z',
          updated_at: '2026-04-18T00:00:00Z',
        },
      ],
    });
  }),

  http.post(`${BASE}/conversations`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'new-conv-id',
      title: body.title,
      model_id: body.model_id,
      system_prompt: body.system_prompt,
      created_at: '2026-04-18T00:00:00Z',
      updated_at: '2026-04-18T00:00:00Z',
    }, { status: 201 });
  }),

  http.get(`${BASE}/conversations/:id`, ({ params }) => {
    return HttpResponse.json({
      id: params.id,
      title: 'Test Chat',
      model_id: 'default',
      created_at: '2026-04-18T00:00:00Z',
      updated_at: '2026-04-18T00:00:00Z',
    });
  }),

  http.delete(`${BASE}/conversations/:id`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  // Messages
  http.get(`${BASE}/conversations/:id/messages`, () => {
    return HttpResponse.json({
      messages: [
        {
          id: 'msg-1',
          conversation_id: 'conv-1',
          role: 'user',
          content: 'Hello',
          created_at: '2026-04-18T00:00:00Z',
        },
      ],
    });
  }),

  http.post(`${BASE}/conversations/:id/messages`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'new-msg-id',
      conversation_id: 'conv-1',
      role: 'user',
      content: body.content,
      created_at: '2026-04-18T00:00:00Z',
    }, { status: 201 });
  }),

  http.delete(`${BASE}/conversations/:convId/messages/:msgId`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  http.post(`${BASE}/conversations/:id/messages/insert`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'inserted-msg-id',
      conversation_id: 'conv-1',
      role: body.role,
      content: body.content,
      created_at: '2026-04-18T00:00:00Z',
    });
  }),

  http.get(`${BASE}/conversations/:id/usage`, () => {
    return HttpResponse.json({
      used_tokens: 1500,
      limit: 32768,
      model: 'default',
    });
  }),

  http.patch(`${BASE}/conversations/:id/title`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({ title: body.title });
  }),

  http.post(`${BASE}/conversations/:id/fork`, () => {
    return HttpResponse.json({
      conversation: {
        id: 'forked-conv-id',
        title: 'Forked Chat',
        model_id: 'default',
        created_at: '2026-04-18T00:00:00Z',
        updated_at: '2026-04-18T00:00:00Z',
      },
      message_count: 5,
      source_id: 'conv-1',
    });
  }),

  http.patch(`${BASE}/conversations/:id/workspace`, () => {
    return HttpResponse.json({ workspace_id: 'workspace-1' });
  }),

  http.patch(`${BASE}/conversations/:id/model`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  // Models
  http.get(`${BASE}/models`, () => {
    return HttpResponse.json({
      models: [
        { id: 'default', name: 'Default Model', provider: 'OpenAI' },
        { id: 'gpt-4', name: 'GPT-4', provider: 'OpenAI' },
      ],
    });
  }),

  // Prompts
  http.get(`${BASE}/prompts`, () => {
    return HttpResponse.json({
      prompts: [
        {
          id: 'prompt-1',
          name: 'Code Review',
          command: 'review',
          content: 'Review this code',
          version: 2,
          variables: [],
          is_enabled: true,
          tags: ['code'],
          created_at: '2026-04-20T00:00:00Z',
        },
        {
          id: 'prompt-1-v1',
          name: 'Code Review',
          command: 'review',
          content: 'Old review template',
          version: 1,
          variables: [],
          is_enabled: false,
          tags: ['code'],
          created_at: '2026-04-18T00:00:00Z',
        },
      ],
    });
  }),

  http.post(`${BASE}/prompts`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'new-prompt-id',
      ...body,
      version: 1,
      created_at: '2026-04-18T00:00:00Z',
    }, { status: 201 });
  }),

  http.put(`${BASE}/prompts/:id`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'prompt-1',
      ...body,
      version: 2,
      created_at: '2026-04-18T00:00:00Z',
    });
  }),

  http.get(`${BASE}/prompts/commands`, () => {
    return HttpResponse.json({
      prompts: [
        {
          id: 'prompt-1',
          name: 'Code Review',
          command: 'review',
          content: 'Review this code',
          version: 1,
          variables: [],
          is_enabled: true,
          tags: [],
          created_at: '2026-04-18T00:00:00Z',
        },
      ],
    });
  }),

  http.get(`${BASE}/prompts/:id`, ({ params }) => {
    return HttpResponse.json({
      id: params.id,
      name: 'Code Review',
      content: 'Review this code',
      version: 1,
      variables: [],
      is_enabled: true,
      tags: [],
      created_at: '2026-04-18T00:00:00Z',
    });
  }),

  http.delete(`${BASE}/prompts/:id`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  // Workspaces
  http.get(`${BASE}/workspaces`, () => {
    return HttpResponse.json({
      workspaces: [
        {
          id: 'ws-1',
          name: 'Engineering',
          description: 'Engineering workspace',
          created_at: '2026-04-18T00:00:00Z',
        },
      ],
    });
  }),

  http.post(`${BASE}/workspaces`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'new-ws-id',
      name: body.name,
      description: body.description,
      created_at: '2026-04-18T00:00:00Z',
    }, { status: 201 });
  }),

  http.delete(`${BASE}/workspaces/:id`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  http.get(`${BASE}/workspaces/:id/members`, () => {
    return HttpResponse.json({
      members: [
        {
          user_id: '123',
          email: 'alice@example.com',
          display_name: 'Alice',
          role: 'owner',
        },
      ],
    });
  }),

  http.post(`${BASE}/workspaces/:id/members`, () => {
    return new HttpResponse(null, { status: 201 });
  }),

  http.delete(`${BASE}/workspaces/:wsId/members/:userId`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  // Documents
  http.get(`${BASE}/documents`, () => {
    return HttpResponse.json({
      documents: [
        {
          id: 'doc-1',
          filename: 'test.pdf',
          mime_type: 'application/pdf',
          size_bytes: 1024,
          status: 'ready',
          created_at: '2026-04-18T00:00:00Z',
        },
      ],
    });
  }),

  http.post(`${BASE}/documents`, () => {
    return HttpResponse.json({
      id: 'new-doc-id',
      filename: 'uploaded.pdf',
      status: 'processing',
      created_at: '2026-04-18T00:00:00Z',
    }, { status: 201 });
  }),

  http.delete(`${BASE}/documents/:id`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  // Attachments
  http.post(`${BASE}/conversations/:id/attachments`, () => {
    return HttpResponse.json({
      id: 'att-1',
      conversation_id: 'conv-1',
      filename: 'file.txt',
      mime_type: 'text/plain',
      size_bytes: 100,
      category: 'text',
      mode: 'full',
      created_at: '2026-04-18T00:00:00Z',
    }, { status: 201 });
  }),

  http.delete(`${BASE}/conversations/:convId/attachments/:attId`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  http.patch(`${BASE}/conversations/:convId/attachments/:attId/mode`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  // Tokens (PATs)
  http.get(`${BASE}/auth/tokens`, () => {
    return HttpResponse.json({
      tokens: [
        {
          id: 'token-1',
          name: 'CI Token',
          created_at: '2026-04-18T00:00:00Z',
        },
      ],
    });
  }),

  http.post(`${BASE}/auth/tokens`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'new-token-id',
      name: body.name,
      token: 'pat_secret_token_value',
      created_at: '2026-04-18T00:00:00Z',
    }, { status: 201 });
  }),

  http.delete(`${BASE}/auth/tokens/:id`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  // Admin - Providers
  http.get(`${BASE}/admin/providers`, () => {
    return HttpResponse.json({
      providers: [
        {
          id: 'prov-1',
          name: 'OpenAI Production',
          type: 'openai',
          enabled: true,
          created_at: '2026-04-18T00:00:00Z',
        },
      ],
    });
  }),

  http.post(`${BASE}/admin/providers`, () => {
    return HttpResponse.json({
      id: 'new-prov-id',
      name: 'Test Provider',
      type: 'openai',
      enabled: true,
      created_at: '2026-04-18T00:00:00Z',
    }, { status: 201 });
  }),

  http.post(`${BASE}/admin/providers/test`, () => {
    return HttpResponse.json({
      success: true,
      model_count: 5,
    });
  }),

  http.put(`${BASE}/admin/providers/:id/enabled`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  http.delete(`${BASE}/admin/providers/:id`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  http.get(`${BASE}/admin/providers/:id/models`, () => {
    return HttpResponse.json({
      models: [
        { model_id: 'gpt-4', display_name: 'GPT-4', is_enabled: true, max_context_tokens: 8192 },
      ],
    });
  }),

  // Admin - Users
  http.get(`${BASE}/admin/users`, () => {
    return HttpResponse.json({
      users: [
        {
          id: '123',
          email: 'alice@example.com',
          display_name: 'Alice',
          groups: ['engineering'],
        },
      ],
    });
  }),

  http.get(`${BASE}/users/search`, ({ request }) => {
    const url = new URL(request.url);
    const email = url.searchParams.get('email');
    return HttpResponse.json({
      users: email ? [{ id: '456', email, display_name: 'User' }] : [],
    });
  }),

  // Admin - Audit
  http.get(`${BASE}/admin/audit`, () => {
    return HttpResponse.json({
      events: [
        {
          id: 'audit-1',
          action: 'user.login',
          user_id: '123',
          timestamp: '2026-04-18T00:00:00Z',
          metadata: {},
        },
      ],
    });
  }),

  // Admin - Config
  http.get(`${BASE}/admin/system/:key`, ({ params }) => {
    return HttpResponse.json({ key: params.key, value: 'test-value' });
  }),

  http.put(`${BASE}/admin/system/:key`, () => {
    return new HttpResponse(null, { status: 204 });
  }),

  // Agent Blueprints
  http.get(`${BASE}/workspaces/:wsId/blueprints`, () => {
    return HttpResponse.json({
      blueprints: [
        {
          id: 'bp-1',
          workspace_id: 'ws-1',
          slug: 'test-agent',
          name: 'Test Agent',
          description: 'A test agent',
          status: 'published',
          visibility: 'org',
          current_version_id: 'v-1',
          created_at: '2026-04-23T00:00:00Z',
          updated_at: '2026-04-23T00:00:00Z',
        },
      ],
    });
  }),

  http.post(`${BASE}/workspaces/:wsId/blueprints`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'bp-1',
      workspace_id: 'ws-1',
      slug: body.slug,
      name: body.name,
      description: body.description || '',
      status: 'draft',
      visibility: 'private',
      current_version_id: null,
      created_at: '2026-04-23T00:00:00Z',
      updated_at: '2026-04-23T00:00:00Z',
    }, { status: 201 });
  }),

  http.post(`${BASE}/workspaces/:wsId/blueprints/:id/versions`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'v-1',
      blueprint_id: 'bp-1',
      version: body.version,
      manifest: body.manifest,
      published_at: '2026-04-23T00:00:00Z',
      created_at: '2026-04-23T00:00:00Z',
    }, { status: 201 });
  }),

  // Agent Installs
  http.get(`${BASE}/workspaces/:wsId/installs`, () => {
    return HttpResponse.json({
      installs: [
        {
          id: 'install-1',
          workspace_id: 'ws-1',
          blueprint_id: 'bp-1',
          blueprint_version_id: 'v-1',
          display_name: 'My Agent',
          status: 'active',
          update_channel: 'pinned',
          overrides: null,
          blueprint_name: 'Test Agent',
          version_string: '1.0.0',
          created_at: '2026-04-23T00:00:00Z',
          updated_at: '2026-04-23T00:00:00Z',
        },
      ],
    });
  }),

  http.post(`${BASE}/workspaces/:wsId/installs`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'install-1',
      workspace_id: 'ws-2',
      blueprint_id: body.blueprint_id,
      blueprint_version_id: body.blueprint_version_id,
      display_name: body.display_name,
      status: 'active',
      update_channel: 'pinned',
      overrides: null,
      created_at: '2026-04-23T00:00:00Z',
      updated_at: '2026-04-23T00:00:00Z',
    }, { status: 201 });
  }),

  http.put(`${BASE}/workspaces/:wsId/installs/:id/version`, async ({ request }) => {
    const body = await request.json() as any;
    return HttpResponse.json({
      id: 'install-1',
      workspace_id: 'ws-1',
      blueprint_id: 'bp-1',
      blueprint_version_id: body.version_id,
      display_name: 'My Agent',
      status: 'active',
      update_channel: 'pinned',
      overrides: null,
      created_at: '2026-04-23T00:00:00Z',
      updated_at: '2026-04-23T00:00:00Z',
    });
  }),

  // Health check
  http.get('/readyz', () => {
    return HttpResponse.json({
      status: {
        db: 'ok',
        spicedb: 'ok',
        providers: 'ok',
        rag: 'ok',
      },
    });
  }),
];
