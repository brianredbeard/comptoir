import {
  LoginPage as PFLoginPage,
  LoginForm,
} from '@patternfly/react-core';

export function LoginPage() {
  const handleLogin = () => {
    window.location.href = '/api/v1/auth/login';
  };

  return (
    <PFLoginPage
      loginTitle="Chat Platform"
      loginSubtitle="Sign in with your organization credentials"
      textContent="Enterprise AI chat platform powered by Red Hat technology."
      socialMediaLoginContent={
        <LoginForm
          loginButtonLabel="Sign in with Keycloak"
          onLoginButtonClick={handleLogin}
        />
      }
      socialMediaLoginAriaLabel="Sign in options"
    />
  );
}
