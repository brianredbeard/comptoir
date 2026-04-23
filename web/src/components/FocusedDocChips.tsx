import { Label, LabelGroup } from '@patternfly/react-core';
import { TimesIcon } from '@patternfly/react-icons';
import { Document } from '../api/documents';

interface FocusedDocChipsProps {
  documents: Document[];
  onRemove: (id: string) => void;
}

export function FocusedDocChips({ documents, onRemove }: FocusedDocChipsProps): React.JSX.Element | null {
  if (documents.length === 0) return null;

  return (
    <div style={{ padding: '0.5rem 1rem 0' }}>
      <LabelGroup categoryName="Focused docs">
        {documents.map(doc => (
          <Label
            key={doc.id}
            color="blue"
            onClose={() => onRemove(doc.id)}
            closeBtn={<TimesIcon />}
          >
            {doc.filename}
          </Label>
        ))}
      </LabelGroup>
    </div>
  );
}
