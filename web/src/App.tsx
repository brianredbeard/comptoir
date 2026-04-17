import { Bullseye, Spinner } from '@patternfly/react-core';
import { AuthProvider, useAuth } from './auth/AuthProvider';
import { LoginPage } from './pages/LoginPage';
import { ChatPage } from './pages/ChatPage';
import { AdminPage } from './pages/AdminPage';
import { DocumentsPage } from './pages/DocumentsPage';
import { PromptsPage } from './pages/PromptsPage';
import { TokensPage } from './pages/TokensPage';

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
  if (path === '/admin') return <AdminPage />;
  if (path === '/documents') return <DocumentsPage />;
  if (path === '/prompts') return <PromptsPage />;
  if (path === '/tokens') return <TokensPage />;

  return <ChatPage />;
}

export function App() {
  return (
    <AuthProvider>
      <AppContent />
    </AuthProvider>
  );
}
