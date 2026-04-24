import React from 'react';
import {
  Masthead,
  MastheadBrand,
  MastheadContent,
  MastheadMain,
  Nav,
  NavItem,
  NavList,
  Page,
  PageSidebar,
  PageSidebarBody,
  Toolbar,
  ToolbarContent,
  ToolbarGroup,
  ToolbarItem,
  Button,
} from '@patternfly/react-core';
import { OutlinedQuestionCircleIcon } from '@patternfly/react-icons';
import { useAuth } from '../auth/AuthProvider';
import { useCapabilities } from '../contexts/CapabilitiesProvider';

interface LayoutProps {
  sidebar?: React.ReactNode;
  children: React.ReactNode;
}

export function Layout({ sidebar, children }: LayoutProps) {
  const { user, logout } = useAuth();
  const { capabilities } = useCapabilities();
  const currentPath = window.location.pathname;

  const isLocalMode = capabilities?.Collaboration === false;
  const isAdmin = isLocalMode || user?.groups?.includes('platform-admins');
  const hasSidebar = !!sidebar;

  const masthead = (
    <Masthead>
      <MastheadMain>
        <MastheadBrand>
          <a href="/" style={{ textDecoration: 'none', color: 'var(--pf-t--global--text--color--on-brand--default)', fontSize: '1.1rem', fontWeight: 700, letterSpacing: '0.02em' }}>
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
                    {capabilities?.Documents && (
                      <NavItem isActive={currentPath === '/documents'}>
                        <a href="/documents">Documents</a>
                      </NavItem>
                    )}
                    <NavItem isActive={currentPath === '/prompts'}>
                      <a href="/prompts">Prompts</a>
                    </NavItem>
                    <NavItem isActive={currentPath === '/tokens'}>
                      <a href="/tokens">Tokens</a>
                    </NavItem>
                    <NavItem isActive={currentPath === '/help'}>
                      <a href="/help" style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
                        <OutlinedQuestionCircleIcon />
                        Help
                      </a>
                    </NavItem>
                    {isAdmin && capabilities?.Admin && (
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
                <span style={{ color: 'var(--pf-t--global--text--color--on-brand--default)', fontSize: '0.9rem' }}>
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
    <PageSidebar>
      <PageSidebarBody>{sidebar}</PageSidebarBody>
    </PageSidebar>
  ) : undefined;

  return (
    <Page masthead={masthead} sidebar={sidebarContent}>
      {children}
    </Page>
  );
}
