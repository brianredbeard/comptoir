# MCP Admin And Prompts CRUD Authorization Hardening

Created: 2026-04-23
Status: PENDING
Approved: No
Type: Feature

## Summary

**Goal:** Close the remaining authorization gaps on MCP admin endpoints and prompt CRUD that were identified but scoped out of the principal normalization plan.

**Context:** The principal normalization spec (2026-04-23-keycloak-spicedb-request-authorization.md) established `PrincipalFromContext`, `authz.RequirePermission`, and workspace capability permissions. However, two endpoint families were left without proper workspace-scoped authorization:

1. MCP server creation and allowed-hosts configuration have no permission check beyond authentication.
2. Prompt create/get/update/delete have no workspace-scoped permission checks.

These are pre-existing gaps that became more visible once the principal contract was normalized.

## Acceptance Criteria

### MCP Admin Authorization

- [ ] `POST /mcp/servers` requires `workspace:manage_integrations` — this requires adding a `workspace_id` field to the create request body so the handler knows which workspace to authorize against
- [ ] `PUT /mcp/config/allowed-hosts` requires a system-admin permission or workspace admin role — design decision needed on whether this is a global admin operation or workspace-scoped
- [ ] Negative test: non-admin principal creating MCP server returns 403
- [ ] Negative test: non-admin principal mutating allowed hosts returns 403

### Prompt CRUD Authorization

- [ ] `POST /prompts` requires `workspace:use_prompts` when `workspace_id` is set in the request body
- [ ] `GET /prompts/{id}` requires `workspace:view` on the prompt's workspace (fetch prompt, check workspace)
- [ ] `PUT /prompts/{id}` requires `workspace:edit` on the prompt's workspace
- [ ] `DELETE /prompts/{id}` requires `workspace:edit` on the prompt's workspace
- [ ] Negative test: unauthorized principal reading/writing prompts returns 403

### Design Decisions Needed

- Should MCP server creation require a workspace_id in the request body? Currently workspace association is a separate step via `mcp_workspace_servers`.
- Should allowed-hosts mutation be a global admin operation (new `system:admin` permission) or workspace-scoped?
- Should prompts without a workspace_id be treated as global/personal (no authz check) or should all prompts require workspace context?
