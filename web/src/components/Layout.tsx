import React from 'react';
import {
  Brand,
  Masthead,
  MastheadBrand,
  MastheadContent,
  MastheadMain,
  MastheadToggle,
  Page,
  PageSidebar,
  PageSidebarBody,
  PageToggleButton,
  Toolbar,
  ToolbarContent,
  ToolbarItem,
  Button,
} from '@patternfly/react-core';
import { BarsIcon } from '@patternfly/react-icons';
import { useAuth } from '../auth/AuthProvider';

interface LayoutProps {
  sidebar?: React.ReactNode;
  children: React.ReactNode;
}

export function Layout({ sidebar, children }: LayoutProps) {
  const { user, logout } = useAuth();
  const [sidebarOpen, setSidebarOpen] = React.useState(true);

  const masthead = (
    <Masthead>
      <MastheadMain>
        <MastheadToggle>
          <PageToggleButton
            variant="plain"
            aria-label="Toggle sidebar"
            isSidebarOpen={sidebarOpen}
            onSidebarToggle={() => setSidebarOpen(!sidebarOpen)}
          >
            <BarsIcon />
          </PageToggleButton>
        </MastheadToggle>
        <MastheadBrand>
          <Brand src="" alt="Chat Platform">
            <span style={{ fontSize: '1.2rem', fontWeight: 600, color: 'white' }}>
              Chat Platform
            </span>
          </Brand>
        </MastheadBrand>
      </MastheadMain>
      <MastheadContent>
        <Toolbar>
          <ToolbarContent>
            <ToolbarItem align={{ default: 'alignEnd' }}>
              <span style={{ color: 'white', marginRight: '1rem' }}>
                {user?.display_name || user?.email}
              </span>
              <Button variant="link" onClick={logout} style={{ color: 'white' }}>
                Sign out
              </Button>
            </ToolbarItem>
          </ToolbarContent>
        </Toolbar>
      </MastheadContent>
    </Masthead>
  );

  const sidebarContent = sidebar ? (
    <PageSidebar isSidebarOpen={sidebarOpen}>
      <PageSidebarBody>{sidebar}</PageSidebarBody>
    </PageSidebar>
  ) : undefined;

  return (
    <Page masthead={masthead} sidebar={sidebarContent}>
      {children}
    </Page>
  );
}
