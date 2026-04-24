import { Button, Popover } from '@patternfly/react-core';
import { OutlinedQuestionCircleIcon } from '@patternfly/react-icons';

interface HelpPopoverTriggerProps {
  sectionId: string;
  description: string;
  label?: string;
}

export function HelpPopoverTrigger({ sectionId, description, label }: HelpPopoverTriggerProps): React.JSX.Element {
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
            style={{ color: 'var(--pf-t--global--text--color--brand--default)', textDecoration: 'underline', fontWeight: 500 }}
          >
            Learn more
          </a>
        </div>
      }
    >
      <Button
        variant="link"
        aria-label={label || "Help"}
        icon={<OutlinedQuestionCircleIcon />}
      >
        {label}
      </Button>
    </Popover>
  );
}
