import { Bullseye, Spinner } from '@patternfly/react-core';
import { AuthProvider, useAuth } from './auth/AuthProvider';
import { LoginPage } from './pages/LoginPage';
import { ChatPage } from './pages/ChatPage';
import { AdminPage } from './pages/AdminPage';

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
  if (window.location.pathname === '/admin') {
    return <AdminPage />;
  }

  return <ChatPage />;
}

export function App() {
  return (
    <AuthProvider>
      <AppContent />
    </AuthProvider>
  );
}
