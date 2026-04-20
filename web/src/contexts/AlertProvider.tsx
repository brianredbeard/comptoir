import React, { createContext, useContext, useState, useCallback, useEffect } from 'react';
import { Alert, AlertGroup, AlertActionCloseButton } from '@patternfly/react-core';

type AlertVariant = 'success' | 'danger' | 'warning' | 'info';

interface AppAlert {
  id: string;
  variant: AlertVariant;
  title: string;
  autoDismiss?: number;
}

interface AlertContextType {
  addAlert: (variant: AlertVariant, title: string, autoDismiss?: number) => void;
  removeAlert: (id: string) => void;
}

const AlertContext = createContext<AlertContextType>({
  addAlert: () => {},
  removeAlert: () => {},
});

export function AlertProvider({ children }: { children: React.ReactNode }) {
  const [alerts, setAlerts] = useState<AppAlert[]>([]);

  const addAlert = useCallback((variant: AlertVariant, title: string, autoDismiss = 8000) => {
    const id = crypto.randomUUID();
    setAlerts(prev => [...prev, { id, variant, title, autoDismiss }]);
  }, []);

  const removeAlert = useCallback((id: string) => {
    setAlerts(prev => prev.filter(a => a.id !== id));
  }, []);

  // Auto-dismiss alerts
  useEffect(() => {
    const timers: NodeJS.Timeout[] = [];

    alerts.forEach(alert => {
      if (alert.autoDismiss) {
        const timer = setTimeout(() => {
          removeAlert(alert.id);
        }, alert.autoDismiss);
        timers.push(timer);
      }
    });

    return () => {
      timers.forEach(timer => clearTimeout(timer));
    };
  }, [alerts, removeAlert]);

  return (
    <AlertContext.Provider value={{ addAlert, removeAlert }}>
      {children}
      <AlertGroup isToast isLiveRegion>
        {alerts.map(alert => (
          <Alert
            key={alert.id}
            variant={alert.variant}
            title={alert.title}
            actionClose={
              <AlertActionCloseButton onClose={() => removeAlert(alert.id)} />
            }
          />
        ))}
      </AlertGroup>
    </AlertContext.Provider>
  );
}

export function useAlerts() {
  return useContext(AlertContext);
}
