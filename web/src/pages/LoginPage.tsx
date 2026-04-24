import { useState } from 'react';
import { Button, Form, FormGroup, TextInput } from '@patternfly/react-core';
import { useCapabilities } from '../contexts/CapabilitiesProvider';

interface LoginPageProps {
  authProvider?: string; // For testing - defaults to runtime detection
}

export function LoginPage({ authProvider: authProviderProp }: LoginPageProps = {}) {
  const { capabilities } = useCapabilities();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

  // Detect auth provider: prop (testing) or from capabilities (LOCAL mode has no Collaboration)
  const authProvider = authProviderProp || (capabilities?.Collaboration === false ? 'local' : 'oidc');

  const handleOIDCLogin = () => {
    window.location.href = '/api/v1/auth/login';
  };

  const handleLocalLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setLoading(true);

    try {
      const response = await fetch('/api/v1/auth/local/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username, password }),
      });

      if (!response.ok) {
        const data = await response.json();
        setError(data.message || 'Invalid credentials');
        setLoading(false);
        return;
      }

      // Successful login - reload to initialize session
      window.location.href = '/';
    } catch (err) {
      setError('Login failed. Please try again.');
      setLoading(false);
    }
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
        <p style={{ color: 'var(--pf-t--global--text--color--subtle)' }}>
          {authProvider === 'local' ? 'Local deployment' : 'Enterprise AI chat powered by Red Hat technology'}
        </p>
      </div>

      {authProvider === 'local' ? (
        <Form onSubmit={handleLocalLogin} style={{ width: '300px' }}>
          <FormGroup label="Username" isRequired fieldId="username">
            <TextInput
              id="username"
              value={username}
              onChange={(_e, val) => setUsername(val)}
              isRequired
              aria-label="Username"
            />
          </FormGroup>
          <FormGroup label="Password" isRequired fieldId="password">
            <TextInput
              id="password"
              type="password"
              value={password}
              onChange={(_e, val) => setPassword(val)}
              isRequired
              aria-label="Password"
            />
          </FormGroup>
          {error && (
            <div style={{ color: 'var(--pf-t--global--text--color--status--danger--default)', fontSize: '0.875rem', marginBottom: '1rem' }}>
              {error}
            </div>
          )}
          <Button variant="primary" type="submit" isBlock isLoading={loading}>
            Sign in
          </Button>
        </Form>
      ) : (
        <Button variant="primary" size="lg" onClick={handleOIDCLogin}>
          Sign in with Keycloak
        </Button>
      )}
    </div>
  );
}

