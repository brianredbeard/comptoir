import { useEffect, useState } from 'react';
import { Modal, ModalVariant, ModalHeader, ModalBody, ModalFooter, Button } from '@patternfly/react-core';

export function SessionExpiredModal() {
  const [isOpen, setIsOpen] = useState(false);

  useEffect(() => {
    const handleSessionExpired = () => {
      setIsOpen(true);
    };

    window.addEventListener('session-expired', handleSessionExpired);
    return () => {
      window.removeEventListener('session-expired', handleSessionExpired);
    };
  }, []);

  const handleSignIn = () => {
    window.location.href = '/api/v1/auth/login';
  };

  return (
    <Modal
      variant={ModalVariant.small}
      isOpen={isOpen}
      onClose={() => setIsOpen(false)}
      aria-label="Session expired"
    >
      <ModalHeader title="Session Expired" />
      <ModalBody>
        Your session has expired. Sign in again to continue.
      </ModalBody>
      <ModalFooter>
        <Button variant="primary" onClick={handleSignIn}>
          Sign in
        </Button>
      </ModalFooter>
    </Modal>
  );
}
