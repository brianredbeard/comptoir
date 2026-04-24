import { useState } from 'react';
import { Button, Dropdown, DropdownList, DropdownItem, Flex, MenuToggle, Tooltip } from '@patternfly/react-core';
import { ThumbsUpIcon, ThumbsDownIcon, FlagIcon } from '@patternfly/react-icons';
import { api } from '../api/client';

interface MessageVoteProps {
  conversationId: string;
  messageId: string;
  currentVote: { vote: string; category?: string } | null;
  onVoteChange?: () => void;
}

export function MessageVote({ conversationId, messageId, currentVote, onVoteChange }: MessageVoteProps): React.JSX.Element {
  const [downvoteMenuOpen, setDownvoteMenuOpen] = useState(false);
  const [flagged, setFlagged] = useState(false);

  const handleUpvote = async (): Promise<void> => {
    try {
      if (currentVote?.vote === 'up') {
        await api.removeVote(conversationId, messageId);
      } else {
        await api.voteMessage(conversationId, messageId, 'up');
      }
      onVoteChange?.();
    } catch (err) {
      console.error('Vote failed:', err);
    }
  };

  const handleDownvote = async (category: string): Promise<void> => {
    try {
      await api.voteMessage(conversationId, messageId, 'down', category);
      setDownvoteMenuOpen(false);
      onVoteChange?.();
    } catch (err) {
      console.error('Vote failed:', err);
    }
  };

  const handleFlag = async (): Promise<void> => {
    if (!confirm('Flag this message for moderation review?')) {
      return;
    }
    try {
      await api.flagMessage(conversationId, messageId);
      setFlagged(true);
    } catch (err) {
      console.error('Flag failed:', err);
    }
  };

  const upActive = currentVote?.vote === 'up';
  const downActive = currentVote?.vote === 'down';

  return (
    <Flex gap={{ default: 'gapSm' }} alignItems={{ default: 'alignItemsCenter' }}>
      <Tooltip content="Thumbs up">
        <Button
          variant="plain"
          aria-label="Thumbs up"
          onClick={handleUpvote}
          style={{ color: upActive ? 'var(--pf-t--global--icon--color--brand--default)' : 'var(--pf-t--global--icon--color--subtle)' }}
        >
          <ThumbsUpIcon />
        </Button>
      </Tooltip>

      <Dropdown
        isOpen={downvoteMenuOpen}
        onOpenChange={setDownvoteMenuOpen}
        toggle={(ref) => (
          <Tooltip content="Thumbs down">
            <MenuToggle
              ref={ref}
              variant="plain"
              aria-label="Thumbs down"
              onClick={() => setDownvoteMenuOpen(!downvoteMenuOpen)}
              style={{ color: downActive ? 'var(--pf-t--global--icon--color--brand--default)' : 'var(--pf-t--global--icon--color--subtle)' }}
            >
              <ThumbsDownIcon />
            </MenuToggle>
          </Tooltip>
        )}
      >
        <DropdownList>
          <DropdownItem onClick={() => handleDownvote('inaccurate')}>
            Inaccurate
          </DropdownItem>
          <DropdownItem onClick={() => handleDownvote('harmful')}>
            Harmful
          </DropdownItem>
          <DropdownItem onClick={() => handleDownvote('unhelpful')}>
            Unhelpful
          </DropdownItem>
          <DropdownItem onClick={() => handleDownvote('off_topic')}>
            Off-topic
          </DropdownItem>
        </DropdownList>
      </Dropdown>

      <Tooltip content="Flag for moderation">
        <Button
          variant="plain"
          aria-label="Flag"
          onClick={handleFlag}
          style={{ color: flagged ? 'var(--pf-t--global--icon--color--status--danger--default)' : 'var(--pf-t--global--icon--color--subtle)' }}
        >
          <FlagIcon />
        </Button>
      </Tooltip>
    </Flex>
  );
}
