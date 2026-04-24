import { useState } from 'react';
import {
  Card,
  CardBody,
  CardTitle,
  Nav,
  NavGroup,
  NavItem,
  NavList,
  PageSection,
  Title,
} from '@patternfly/react-core';
import { Layout } from '../components/Layout';
import { ProviderList } from '../components/admin/ProviderList';
import { UserList } from '../components/admin/UserList';
import { AuditLog } from '../components/admin/AuditLog';
import { UsageDashboard } from '../components/admin/UsageDashboard';
import { ModerationQueue } from '../components/admin/ModerationQueue';
import { MCPServerManager } from '../components/admin/MCPServerManager';
import { HelpPopover } from '../components/help/HelpPopover';

type Section = 'overview' | 'providers' | 'mcp-servers' | 'users' | 'budgets' | 'usage' | 'audit' | 'moderation' | 'deleted-messages';

export function AdminPage(): React.JSX.Element {
  const [activeSection, setActiveSection] = useState<Section>('overview');

  const renderContent = (): React.JSX.Element => {
    switch (activeSection) {
      case 'overview':
        return (
          <div style={{ padding: '1.5rem' }}>
            <Title headingLevel="h2" style={{ marginBottom: '1.5rem' }}>Admin Overview</Title>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(300px, 100%), 1fr))', gap: '1rem' }}>
              {/* Infrastructure Card */}
              <Card isClickable onClick={() => setActiveSection('providers')}>
                <CardTitle>Infrastructure</CardTitle>
                <CardBody>
                  <p style={{ marginBottom: '0.75rem', color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.875rem' }}>
                    Configure AI providers and automation services
                  </p>
                  <ul style={{ margin: 0, paddingLeft: '1.25rem', fontSize: '0.875rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                    <li>Providers</li>
                    <li>MCP Servers</li>
                  </ul>
                </CardBody>
              </Card>

              {/* Governance Card */}
              <Card isClickable onClick={() => setActiveSection('users')}>
                <CardTitle>Governance</CardTitle>
                <CardBody>
                  <p style={{ marginBottom: '0.75rem', color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.875rem' }}>
                    Manage users, budgets, and usage tracking
                  </p>
                  <ul style={{ margin: 0, paddingLeft: '1.25rem', fontSize: '0.875rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                    <li>Users</li>
                    <li>Budgets</li>
                    <li>Usage & Costs</li>
                  </ul>
                </CardBody>
              </Card>

              {/* Safety & Audit Card */}
              <Card isClickable onClick={() => setActiveSection('audit')}>
                <CardTitle>Safety & Audit</CardTitle>
                <CardBody>
                  <p style={{ marginBottom: '0.75rem', color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.875rem' }}>
                    Review compliance, moderation, and audit logs
                  </p>
                  <ul style={{ margin: 0, paddingLeft: '1.25rem', fontSize: '0.875rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                    <li>Audit Log</li>
                    <li>Moderation</li>
                    <li>Deleted Messages</li>
                  </ul>
                </CardBody>
              </Card>
            </div>
          </div>
        );

      case 'providers':
        return <ProviderList />;

      case 'mcp-servers':
        return <MCPServerManager />;

      case 'users':
        return <UserList />;

      case 'budgets':
        return (
          <div style={{ padding: '2rem', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
            <h3 style={{ marginBottom: '1rem' }}>Budget Manager — Not Yet Available</h3>
            <p>Budget management will allow you to set spending limits and track costs per user.</p>
          </div>
        );

      case 'usage':
        return <UsageDashboard />;

      case 'audit':
        return <AuditLog />;

      case 'moderation':
        return <ModerationQueue />;

      case 'deleted-messages':
        return (
          <div style={{ padding: '2rem', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
            <h3 style={{ marginBottom: '1rem' }}>Deleted Messages — Not Yet Available</h3>
            <p>Deleted message review will allow admins to view soft-deleted messages for compliance purposes.</p>
          </div>
        );

      default:
        return <div>Unknown section</div>;
    }
  };

  return (
    <Layout>
      <PageSection>
        <Title headingLevel="h1" style={{ marginBottom: '1rem', display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
          Administration
          <HelpPopover
            sectionId="administration"
            description="Manage AI providers, models, users, audit logs, usage costs, and flagged content. Admin access required."
          />
        </Title>

        {/* Nav + Content split */}
        <div style={{ display: 'flex', flexDirection: 'row', flexWrap: 'wrap', gap: '1px', background: 'var(--pf-t--global--border--color--default)', borderRadius: '8px', overflow: 'hidden', minHeight: '500px' }}>
          {/* Left nav */}
          <div style={{ width: '220px', minWidth: 'min(200px, 100%)', flexShrink: 1, flexBasis: '200px', background: 'var(--pf-t--global--background--color--primary--default)' }}>
            <Nav>
              <NavList>
                <NavItem isActive={activeSection === 'overview'} onClick={() => setActiveSection('overview')}>
                  Overview
                </NavItem>

                <NavGroup title="Infrastructure">
                  <NavItem isActive={activeSection === 'providers'} onClick={() => setActiveSection('providers')}>
                    Providers
                  </NavItem>
                  <NavItem isActive={activeSection === 'mcp-servers'} onClick={() => setActiveSection('mcp-servers')}>
                    MCP Servers
                  </NavItem>
                </NavGroup>

                <NavGroup title="Governance">
                  <NavItem isActive={activeSection === 'users'} onClick={() => setActiveSection('users')}>
                    Users
                  </NavItem>
                  <NavItem isActive={activeSection === 'budgets'} onClick={() => setActiveSection('budgets')}>
                    Budgets
                  </NavItem>
                  <NavItem isActive={activeSection === 'usage'} onClick={() => setActiveSection('usage')}>
                    Usage & Costs
                  </NavItem>
                </NavGroup>

                <NavGroup title="Safety & Audit">
                  <NavItem isActive={activeSection === 'audit'} onClick={() => setActiveSection('audit')}>
                    Audit Log
                  </NavItem>
                  <NavItem isActive={activeSection === 'moderation'} onClick={() => setActiveSection('moderation')}>
                    Moderation
                  </NavItem>
                  <NavItem isActive={activeSection === 'deleted-messages'} onClick={() => setActiveSection('deleted-messages')}>
                    Deleted Messages
                  </NavItem>
                </NavGroup>
              </NavList>
            </Nav>
          </div>

          {/* Right content area */}
          <div style={{ flex: 1, background: 'var(--pf-t--global--background--color--primary--default)', padding: '1rem' }}>
            {renderContent()}
          </div>
        </div>
      </PageSection>
    </Layout>
  );
}
