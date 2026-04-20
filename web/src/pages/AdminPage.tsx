import { Tab, Tabs, TabTitleText, PageSection } from '@patternfly/react-core';
import { useState } from 'react';
import { Layout } from '../components/Layout';
import { ProviderList } from '../components/admin/ProviderList';
import { UserList } from '../components/admin/UserList';
import { AuditLog } from '../components/admin/AuditLog';
import { UsageDashboard } from '../components/admin/UsageDashboard';
import { ModerationQueue } from '../components/admin/ModerationQueue';
import { HelpTooltip } from '../components/help/HelpTooltip';

export function AdminPage() {
  const [activeTab, setActiveTab] = useState(0);

  return (
    <Layout>
      <PageSection>
        <h1 style={{ marginBottom: '1rem', display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
          Administration
          <HelpTooltip
            sectionId="administration"
            description="Manage AI providers, models, users, audit logs, usage costs, and flagged content. Admin access required."
          />
        </h1>
        <Tabs activeKey={activeTab} onSelect={(_e, key) => setActiveTab(key as number)}>
          <Tab eventKey={0} title={<TabTitleText>Providers</TabTitleText>}>
            <div style={{ padding: '1rem 0' }}><ProviderList /></div>
          </Tab>
          <Tab eventKey={1} title={<TabTitleText>Users</TabTitleText>}>
            <div style={{ padding: '1rem 0' }}><UserList /></div>
          </Tab>
          <Tab eventKey={2} title={<TabTitleText>Audit Log</TabTitleText>}>
            <div style={{ padding: '1rem 0' }}><AuditLog /></div>
          </Tab>
          <Tab eventKey={3} title={<TabTitleText>Usage & Costs</TabTitleText>}>
            <div style={{ padding: '1rem 0' }}><UsageDashboard /></div>
          </Tab>
          <Tab eventKey={4} title={<TabTitleText>Moderation</TabTitleText>}>
            <div style={{ padding: '1rem 0' }}><ModerationQueue /></div>
          </Tab>
        </Tabs>
      </PageSection>
    </Layout>
  );
}
