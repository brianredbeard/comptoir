import { useState } from 'react';
import { Button, Popover } from '@patternfly/react-core';
import { OutlinedQuestionCircleIcon } from '@patternfly/react-icons';

interface HelpTooltipProps {
  sectionId: string;
  description: string;
}

export function HelpTooltip({ sectionId, description }: HelpTooltipProps): React.JSX.Element {
  const [isOpen, setIsOpen] = useState(false);

  return (
    <Popover
      aria-label="Help information"
      position="auto"
      bodyContent={
        <div>
          <p style={{ marginBottom: '1rem' }}>{description}</p>
          <a
            href={`/help#${sectionId}`}
            style={{ color: '#06c', textDecoration: 'underline', fontWeight: 500 }}
            onClick={() => setIsOpen(false)}
          >
            Learn more
          </a>
        </div>
      }
      isVisible={isOpen}
      shouldClose={() => setIsOpen(false)}
      shouldOpen={() => setIsOpen(true)}
    >
      <Button
        variant="plain"
        aria-label="Help"
        onClick={() => setIsOpen(!isOpen)}
        style={{
          padding: '0.25rem',
          minWidth: 'auto',
          display: 'inline-flex',
          verticalAlign: 'middle',
        }}
      >
        <OutlinedQuestionCircleIcon
          style={{
            fontSize: '1rem',
            color: '#6a6e73',
          }}
        />
      </Button>
    </Popover>
  );
}
