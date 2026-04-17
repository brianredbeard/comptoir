import React from 'react';
import {
  Masthead,
  MastheadBrand,
  MastheadContent,
  MastheadMain,
  MastheadToggle,
  Nav,
  NavItem,
  NavList,
  Page,
  PageSidebar,
  PageSidebarBody,
  PageToggleButton,
  Toolbar,
  ToolbarContent,
  ToolbarGroup,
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
  const currentPath = window.location.pathname;

  const isAdmin = user?.groups?.includes('platform-admins');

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
          <a href="/" style={{ textDecoration: 'none', color: 'white', fontSize: '1.2rem', fontWeight: 600 }}>
            Chat Platform
          </a>
        </MastheadBrand>
      </MastheadMain>
      <MastheadContent>
        <Toolbar isFullHeight>
          <ToolbarContent>
            <ToolbarGroup align={{ default: 'alignStart' }}>
              <ToolbarItem>
                <Nav variant="horizontal">
                  <NavList>
                    <NavItem isActive={currentPath === '/'}>
                      <a href="/">Chat</a>
                    </NavItem>
                    <NavItem isActive={currentPath === '/documents'}>
                      <a href="/documents">Documents</a>
                    </NavItem>
                    <NavItem isActive={currentPath === '/prompts'}>
                      <a href="/prompts">Prompts</a>
                    </NavItem>
                    <NavItem isActive={currentPath === '/tokens'}>
                      <a href="/tokens">Tokens</a>
                    </NavItem>
                    {isAdmin && (
                      <NavItem isActive={currentPath === '/admin'}>
                        <a href="/admin">Admin</a>
                      </NavItem>
                    )}
                  </NavList>
                </Nav>
              </ToolbarItem>
            </ToolbarGroup>
            <ToolbarGroup align={{ default: 'alignEnd' }}>
              <ToolbarItem>
                <span style={{ color: 'var(--pf-t--global--text--color--on-brand--default)', marginRight: '1rem' }}>
                  {user?.display_name || user?.email}
                </span>
              </ToolbarItem>
              <ToolbarItem>
                <Button variant="plain" onClick={logout} style={{ color: 'var(--pf-t--global--text--color--on-brand--default)' }}>
                  Sign out
                </Button>
              </ToolbarItem>
            </ToolbarGroup>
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
