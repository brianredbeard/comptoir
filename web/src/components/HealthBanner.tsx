import { Alert } from '@patternfly/react-core';

interface HealthBannerProps {
  db: string;
  spicedb: string;
  providers: string;
}

export function HealthBanner({ db, spicedb, providers }: HealthBannerProps) {
  // Only show banner when something is degraded
  if (db === 'ok' && providers === 'ok' && spicedb === 'ok') {
    return null;
  }

  // Priority: db error > providers unavailable > spicedb error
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

  if (spicedb === 'error' || spicedb === 'unavailable') {
    return (
      <Alert variant="warning" isInline title="Authorization service degraded — access limited to conversation owners" style={{ marginBottom: '1rem' }} />
    );
  }

  return null;
}
