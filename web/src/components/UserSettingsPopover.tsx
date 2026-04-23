import { useState } from 'react';
import {
  Dropdown,
  DropdownList,
  DropdownItem,
  MenuToggle,
  FormGroup,
  TextInput,
  Button,
} from '@patternfly/react-core';
import { CogIcon } from '@patternfly/react-icons';
import { api } from '../api/client';

interface UserSettingsPopoverProps {
  isOpen: boolean;
  onClose: () => void;
}

export function UserSettingsPopover({ isOpen, onClose }: UserSettingsPopoverProps): React.JSX.Element {
  const [costCenter, setCostCenter] = useState('');

  const handleSave = async (): Promise<void> => {
    await api.updateMyProfile({ default_cost_center: costCenter.trim() });
    onClose();
  };

  return (
    <Dropdown
      isOpen={isOpen}
      onOpenChange={(open) => !open && onClose()}
      toggle={(toggleRef) => (
        <MenuToggle ref={toggleRef} onClick={() => onClose()} icon={<CogIcon />} variant="plain">
          Settings
        </MenuToggle>
      )}
    >
      <DropdownList>
        <DropdownItem isDisabled>
          <div style={{ padding: '0.5rem', minWidth: '280px' }}>
            <FormGroup label="Default Cost Center" fieldId="default-cost-center">
              <TextInput
                id="default-cost-center"
                placeholder="e.g., ENG-2026-AI"
                value={costCenter}
                onChange={(_e, v) => setCostCenter(v)}
              />
            </FormGroup>
            <Button variant="primary" size="sm" onClick={handleSave} style={{ marginTop: '0.5rem' }}>
              Save
            </Button>
          </div>
        </DropdownItem>
      </DropdownList>
    </Dropdown>
  );
}
