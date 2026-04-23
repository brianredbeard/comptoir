import { Alert } from '@patternfly/react-core';
import { useCapabilities } from '../contexts/CapabilitiesProvider';

interface HealthBannerProps {
  db: string;
  spicedb: string;
  providers: string;
}

export function HealthBanner({ db, spicedb, providers }: HealthBannerProps) {
  const { capabilities } = useCapabilities();

  // In LOCAL mode, spicedb unavailable is expected behavior, not degradation
  const isLocalMode = capabilities?.Collaboration === false;

  // Only show banner when something is degraded
  if (db === 'ok' && providers === 'ok' && (isLocalMode || spicedb === 'ok')) {
    return null;
  }

  // Priority: db error > providers unavailable > spicedb error (only in STANDARD/SCALED)
  if (db === 'error') {
    return (
      <Alert variant="danger" isInline title="Database unavailable — service is down" style={{ marginBottom: '1rem' }} />
    );
  }

  if (providers === 'unavailable' || providers === 'error') {
    return (
      <Alert variant="danger" isInline title="AI models unavailable — chat features are disabled" style={{ marginBottom: '1rem' }} />
    );
  }

  // Only show SpiceDB errors in STANDARD/SCALED modes
  if (!isLocalMode && (spicedb === 'error' || spicedb === 'unavailable')) {
    return (
      <Alert variant="warning" isInline title="Authorization service degraded — access limited to conversation owners" style={{ marginBottom: '1rem' }} />
    );
  }

  return null;
}
