import { Bullseye, Spinner } from '@patternfly/react-core';
import { AuthProvider, useAuth } from './auth/AuthProvider';
import { LoginPage } from './pages/LoginPage';
import { Layout } from './components/Layout';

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

  return (
    <Layout>
      <Bullseye>
        <div style={{ textAlign: 'center' }}>
          <h1>Welcome, {user.display_name}!</h1>
          <p>Chat interface coming in Task 12.</p>
        </div>
      </Bullseye>
    </Layout>
  );
}

export function App() {
  return (
    <AuthProvider>
      <AppContent />
    </AuthProvider>
  );
}
