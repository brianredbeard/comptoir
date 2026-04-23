package auth

// ServiceAccount represents a service account principal authenticated via client credentials.
//
// Workspace Assignment:
// Service accounts do not have local user rows. They authenticate via Keycloak client credentials
// and are represented in SpiceDB with subject type "service_account".
//
// To grant a service account access to a workspace, a workspace admin must write the appropriate
// SpiceDB relationship via the workspace member management API:
//
//   workspace:<workspace_id>#viewer@service_account:<client_id>
//
// The relationship can be created through the existing POST /workspaces/{id}/members endpoint
// by specifying the service account's client ID as the user_id and setting the appropriate role.
// This is an administrative action performed by a workspace owner or admin.
//
// Service accounts without workspace relationships will receive 403 Forbidden on workspace-scoped
// endpoints, even when authenticated.
