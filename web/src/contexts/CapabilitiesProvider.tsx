import { createContext, useContext, useEffect, useState, ReactNode } from 'react';
import { Bullseye, EmptyState, EmptyStateBody, EmptyStateHeader, EmptyStateIcon, Alert } from '@patternfly/react-core';
import { ExclamationCircleIcon } from '@patternfly/react-icons';

export interface Capabilities {
  Conversations: boolean;
  Prompts: boolean;
  Workspace: boolean;
  Sharing: boolean;
  PATs: boolean;
  Settings: boolean;
  Collaboration: boolean;
  Admin: boolean;
  Documents: boolean;
  RAG: boolean;
  MCPGovernance: boolean;
  UsageAnalytics: boolean;
  Moderation: boolean;
}

interface CapabilitiesContextValue {
  capabilities: Capabilities | null;
  loading: boolean;
  error: string | null;
}

const CapabilitiesContext = createContext<CapabilitiesContextValue>({
  capabilities: null,
  loading: true,
  error: null,
});

export function CapabilitiesProvider({ children }: { children: ReactNode }) {
  const [capabilities, setCapabilities] = useState<Capabilities | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const fetchCapabilities = async (attempt: number) => {
      try {
        const res = await fetch('/api/v1/capabilities');
        if (!res.ok) {
          throw new Error(`HTTP ${res.status}`);
        }
        const data = await res.json();
        setCapabilities(data);
        setLoading(false);
        setError(null);
      } catch (err) {
        console.error(`Failed to fetch capabilities (attempt ${attempt}/3):`, err);

        if (attempt < 3) {
          // Retry with exponential backoff
          const delay = Math.pow(2, attempt) * 1000; // 1s, 2s, 4s
          setTimeout(() => {
            fetchCapabilities(attempt + 1);
          }, delay);
        } else {
          // After 3 failures, default to degraded capabilities (core features only)
          setError('Failed to load capabilities from server');
          setCapabilities({
            Conversations: true,
            Prompts: true,
            Workspace: true,
            Sharing: true,
            PATs: true,
            Settings: true,
            Collaboration: false,
            Admin: false,
            Documents: false,
            RAG: false,
            MCPGovernance: false,
            UsageAnalytics: false,
            Moderation: false,
          });
          setLoading(false);
        }
      }
    };

    fetchCapabilities(1);
  }, []);

  // Show error banner if capabilities failed to load after retries
  if (error && !loading) {
    return (
      <Bullseye>
        <EmptyState>
          <EmptyStateHeader
            titleText="Unable to connect to server"
            headingLevel="h2"
            icon={<EmptyStateIcon icon={ExclamationCircleIcon} color="var(--pf-t--global--icon--color--status--danger--default)" />}
          />
          <EmptyStateBody>
            Please check that the server is running and try refreshing the page.
          </EmptyStateBody>
          <EmptyStateBody>
            <Alert variant="danger" isInline isPlain title={error} />
          </EmptyStateBody>
        </EmptyState>
      </Bullseye>
    );
  }

  return (
    <CapabilitiesContext.Provider value={{ capabilities, loading, error }}>
      {children}
    </CapabilitiesContext.Provider>
  );
}

export function useCapabilities(): CapabilitiesContextValue {
  return useContext(CapabilitiesContext);
}
