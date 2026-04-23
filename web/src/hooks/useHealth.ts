import { useEffect, useState } from 'react';

interface HealthStatus {
  db: string;
  spicedb: string;
  providers: string;
  rag: string;
}

export function useHealth() {
  const [health, setHealth] = useState<HealthStatus>({
    db: 'ok',
    spicedb: 'ok',
    providers: 'ok',
    rag: 'unknown',
  });

  useEffect(() => {
    const fetchHealth = async () => {
      // Skip if tab is hidden
      if (document.hidden) return;

      try {
        const resp = await fetch('/readyz', { credentials: 'include' });
        if (resp.ok) {
          const data = await resp.json();
          if (data.status) {
            setHealth(data.status);
          }
        }
      } catch (err) {
        console.error('Health check failed:', err);
      }
    };

    // Initial fetch
    fetchHealth();

    // Poll every 30 seconds
    const interval = setInterval(fetchHealth, 30000);

    return () => {
      clearInterval(interval);
    };
  }, []);

  return health;
}
