import { useState } from 'react';
import { Button, Popover } from '@patternfly/react-core';
import { OutlinedQuestionCircleIcon } from '@patternfly/react-icons';

interface HelpTriggerProps {
  sectionId: string;
  description: string;
  label?: string;
}

export function HelpTrigger({ sectionId, description, label }: HelpTriggerProps): React.JSX.Element {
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
        variant="link"
        aria-label={label || "Help"}
        onClick={() => setIsOpen(!isOpen)}
        icon={<OutlinedQuestionCircleIcon />}
      >
        {label}
      </Button>
    </Popover>
  );
}
