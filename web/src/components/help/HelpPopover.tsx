import { Button, Popover } from '@patternfly/react-core';
import { OutlinedQuestionCircleIcon } from '@patternfly/react-icons';

interface HelpPopoverProps {
  sectionId: string;
  description: string;
}

export function HelpPopover({ sectionId, description }: HelpPopoverProps): React.JSX.Element {
  return (
    <Popover
      aria-label="Help information"
      position="auto"
      triggerAction="click"
      bodyContent={
        <div>
          <p style={{ marginBottom: '1rem' }}>{description}</p>
          <a
            href={`/help#${sectionId}`}
            style={{ color: '#06c', textDecoration: 'underline', fontWeight: 500 }}
          >
            Learn more
          </a>
        </div>
      }
    >
      <Button
        variant="plain"
        aria-label="Help"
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
