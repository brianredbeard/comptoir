import { Card, CardBody, Bullseye } from '@patternfly/react-core';
import { PromptTemplate } from '../api/prompts';
import { HelpPopoverTrigger } from './help/HelpPopoverTrigger';

interface ChatWelcomePanelProps {
  prompts: PromptTemplate[];
  onSelectPrompt: (promptId: string) => void;
}

export function ChatWelcomePanel({ prompts, onSelectPrompt }: ChatWelcomePanelProps): React.JSX.Element {
  const enabledPrompts = prompts.filter(p => p.is_enabled).slice(0, 5);

  return (
    <Bullseye>
      <div style={{ textAlign: 'center', maxWidth: '800px', padding: '2rem' }}>
        <h2>Start a conversation</h2>
        <p style={{ color: 'var(--pf-t--global--text--color--subtle)', marginBottom: '2rem' }}>
          Your model and prompt are set in the bar above. Choose a prompt to get started, or just type a message.
        </p>

        {enabledPrompts.length > 0 ? (
          <>
            <div style={{ display: 'flex', gap: '1rem', justifyContent: 'center', flexWrap: 'wrap', marginBottom: '2rem' }}>
              {enabledPrompts.map(p => (
                <Card
                  key={p.id}
                  isClickable
                  onClick={() => onSelectPrompt(p.id)}
                  style={{ minWidth: '200px', cursor: 'pointer' }}
                >
                  <CardBody>
                    <div style={{ fontWeight: 600, marginBottom: '0.5rem' }}>{p.name}</div>
                    <div style={{ fontSize: '0.85rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                      {p.content.substring(0, 80)}...
                    </div>
                  </CardBody>
                </Card>
              ))}
            </div>

            <div>
              <HelpPopoverTrigger
                sectionId="chat-setup"
                description="Choose your model, prompt template, and workspace before starting a conversation. Your selections will be used when you send your first message."
                label="Need help getting started?"
              />
            </div>
          </>
        ) : (
          <p style={{ color: 'var(--pf-t--global--text--color--subtle)' }}>Type a message below to start chatting.</p>
        )}
      </div>
    </Bullseye>
  );
}
