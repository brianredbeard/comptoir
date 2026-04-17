import { Button } from '@patternfly/react-core';

export function LoginPage() {
  const handleLogin = () => {
    window.location.href = '/api/v1/auth/login';
  };

  return (
    <div style={{
      display: 'flex',
      flexDirection: 'column',
      alignItems: 'center',
      justifyContent: 'center',
      minHeight: '100vh',
      gap: '2rem',
    }}>
      <div style={{ textAlign: 'center' }}>
        <h1 style={{ fontSize: '2rem', marginBottom: '0.5rem' }}>Chat Platform</h1>
        <p style={{ color: '#6a6e73' }}>Enterprise AI chat powered by Red Hat technology</p>
      </div>
      <Button variant="primary" size="lg" onClick={handleLogin}>
        Sign in with Keycloak
      </Button>
    </div>
  );
}
