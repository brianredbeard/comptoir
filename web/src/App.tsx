import { Bullseye, Spinner } from '@patternfly/react-core';
import { AuthProvider, useAuth } from './auth/AuthProvider';
import { AlertProvider } from './contexts/AlertProvider';
import { CapabilitiesProvider, useCapabilities } from './contexts/CapabilitiesProvider';
import { SessionExpiredModal } from './components/SessionExpiredModal';
import { SharedConversationView } from './components/SharedConversationView';
import { LoginPage } from './pages/LoginPage';
import { ChatPage } from './pages/ChatPage';
import { AdminPage } from './pages/AdminPage';
import { DocumentsPage } from './pages/DocumentsPage';
import { PromptsPage } from './pages/PromptsPage';
import { TokensPage } from './pages/TokensPage';
import { HelpPage } from './pages/HelpPage';

function AppContent() {
  const { user, loading: authLoading } = useAuth();
  const { capabilities, loading: capsLoading } = useCapabilities();

  if (authLoading || capsLoading) {
    return (
      <Bullseye>
        <Spinner size="xl" />
      </Bullseye>
    );
  }

  if (!user) {
    return <LoginPage />;
  }

  // Simple URL-based routing with capability gating
  const path = window.location.pathname;
  if (path.startsWith('/shared/')) return <SharedConversationView />;

  // Gate STANDARD-only routes — redirect to / if capability disabled
  if (path === '/admin') {
    const isLocalMode = capabilities?.Collaboration === false;
    const isAdmin = isLocalMode || user?.groups?.includes('platform-admins');
    if (capabilities?.Admin && isAdmin) return <AdminPage />;
    window.location.href = '/';
    return null;
  }
  if (path === '/documents') {
    if (capabilities?.Documents) return <DocumentsPage />;
    window.location.href = '/';
    return null;
  }

  // Available in all modes
  if (path === '/prompts') return <PromptsPage />;
  if (path === '/tokens') return <TokensPage />;
  if (path === '/help') return <HelpPage />;

  return <ChatPage />;
}

export function App() {
  return (
    <CapabilitiesProvider>
      <AuthProvider>
        <AlertProvider>
          <AppContent />
          <SessionExpiredModal />
        </AlertProvider>
      </AuthProvider>
    </CapabilitiesProvider>
  );
}
