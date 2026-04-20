import { Bullseye, Spinner } from '@patternfly/react-core';
import { AuthProvider, useAuth } from './auth/AuthProvider';
import { AlertProvider } from './contexts/AlertProvider';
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
  const { user, loading } = useAuth();
  if (loading) {
    return (
      <Bullseye>
        <Spinner size="xl" />
      </Bullseye>
    );
  }

  if (!user) {
    return <LoginPage />;
  }

  // Simple URL-based routing
  const path = window.location.pathname;
  if (path.startsWith('/shared/')) return <SharedConversationView />;
  if (path === '/admin') return <AdminPage />;
  if (path === '/documents') return <DocumentsPage />;
  if (path === '/prompts') return <PromptsPage />;
  if (path === '/tokens') return <TokensPage />;
  if (path === '/help') return <HelpPage />;

  return <ChatPage />;
}

export function App() {
  return (
    <AuthProvider>
      <AlertProvider>
        <AppContent />
        <SessionExpiredModal />
      </AlertProvider>
    </AuthProvider>
  );
}
