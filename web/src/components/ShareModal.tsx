import { useState } from 'react';
import {
  Modal,
  ModalVariant,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Form,
  FormGroup,
  Radio,
  TextInput,
  Alert,
} from '@patternfly/react-core';
import { CopyIcon } from '@patternfly/react-icons';
import { api } from '../api/client';

interface ShareModalProps {
  conversationId: string;
  isOpen: boolean;
  onClose: () => void;
}

export function ShareModal({ conversationId, isOpen, onClose }: ShareModalProps): React.JSX.Element {
  const [visibility, setVisibility] = useState<'public' | 'authenticated'>('public');
  const [shareLink, setShareLink] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleCreateLink = async (): Promise<void> => {
    setLoading(true);
    setError(null);
    try {
      const result = await api.shareConversation(conversationId, visibility);
      const fullUrl = `${window.location.origin}/shared/${result.link.token}`;
      setShareLink(fullUrl);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create share link');
    } finally {
      setLoading(false);
    }
  };

  const handleCopyLink = async (): Promise<void> => {
    if (shareLink) {
      try {
        await navigator.clipboard.writeText(shareLink);
      } catch (err) {
        console.error('Failed to copy:', err);
      }
    }
  };

  const handleClose = (): void => {
    setShareLink(null);
    setError(null);
    onClose();
  };

  return (
    <Modal
      variant={ModalVariant.small}
      isOpen={isOpen}
      onClose={handleClose}
      aria-label="Share conversation"
    >
      <ModalHeader title="Share Conversation" />
      <ModalBody>
        {error && <Alert variant="danger" title={error} isInline style={{ marginBottom: '1rem' }} />}

        {!shareLink && (
          <Form>
            <FormGroup label="Who can access this link?" role="radiogroup">
              <Radio
                id="public"
                name="visibility"
                label="Public (anyone with link)"
                description="No login required - anyone with the link can view"
                isChecked={visibility === 'public'}
                onChange={() => setVisibility('public')}
              />
              <Radio
                id="authenticated"
                name="visibility"
                label="Login required"
                description="Recipient must be logged in to view"
                isChecked={visibility === 'authenticated'}
                onChange={() => setVisibility('authenticated')}
              />
            </FormGroup>
          </Form>
        )}

        {shareLink && (
          <div>
            <p style={{ marginBottom: '0.5rem', fontWeight: 'bold' }}>Share link created:</p>
            <TextInput value={shareLink} readOnly aria-label="Share link" />
          </div>
        )}
      </ModalBody>
      <ModalFooter>
        {shareLink ? (
          <Button variant="primary" icon={<CopyIcon />} onClick={handleCopyLink}>
            Copy Link
          </Button>
        ) : (
          <Button variant="primary" onClick={handleCreateLink} isLoading={loading}>
            Create Link
          </Button>
        )}
        <Button variant="link" onClick={handleClose}>
          Close
        </Button>
      </ModalFooter>
    </Modal>
  );
}
