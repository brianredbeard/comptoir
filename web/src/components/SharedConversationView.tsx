import { useEffect, useState } from 'react';
import { Bullseye, Spinner, Alert } from '@patternfly/react-core';
import { Conversation, Message } from '../api/client';
import { MessageList } from './MessageList';

export function SharedConversationView(): React.JSX.Element {
  const [conversation, setConversation] = useState<Conversation | null>(null);
  const [messages, setMessages] = useState<Message[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const token = window.location.pathname.split('/shared/')[1];
    if (!token) {
      setError('Invalid share link');
      setLoading(false);
      return;
    }

    // Use direct fetch to avoid session-expired event on 401
    fetch(`/public/conversations/${token}`, {
      credentials: 'omit',
    })
      .then(async (resp) => {
        if (!resp.ok) {
          throw new Error('Shared conversation not found or expired');
        }
        return resp.json();
      })
      .then((data) => {
        setConversation(data.conversation);
        setMessages(data.messages || []);
        setLoading(false);
      })
      .catch((err) => {
        setError(err.message);
        setLoading(false);
      });
  }, []);

  if (loading) {
    return (
      <Bullseye>
        <Spinner size="xl" />
      </Bullseye>
    );
  }

  if (error) {
    return (
      <div style={{ padding: '2rem' }}>
        <Alert variant="danger" title={error} />
      </div>
    );
  }

  return (
    <div style={{ padding: '2rem' }}>
      <h1>{conversation?.title}</h1>
      <p style={{ color: 'var(--pf-t--global--text--color--subtle)', marginBottom: '2rem' }}>Shared conversation (read-only)</p>
      <MessageList messages={messages} />
    </div>
  );
}
