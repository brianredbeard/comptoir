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
  const hasSidebar = !!sidebar;

  const masthead = (
    <Masthead style={{ backgroundColor: '#151515' }}>
      <MastheadMain>
        {hasSidebar && (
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
        )}
        <MastheadBrand>
          <a href="/" style={{ textDecoration: 'none', color: '#fff', fontSize: '1.1rem', fontWeight: 700, letterSpacing: '0.02em' }}>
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
                <span style={{ color: '#e0e0e0', fontSize: '0.9rem' }}>
                  {user?.display_name || user?.email}
                </span>
              </ToolbarItem>
              <ToolbarItem>
                <Button
                  variant="secondary"
                  isDanger
                  size="sm"
                  onClick={logout}
                >
                  Sign out
                </Button>
              </ToolbarItem>
            </ToolbarGroup>
          </ToolbarContent>
        </Toolbar>
      </MastheadContent>
    </Masthead>
  );

  const sidebarContent = hasSidebar ? (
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
