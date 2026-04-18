import { Card, CardBody, CardHeader, Gallery, GalleryItem } from '@patternfly/react-core';

export type ProviderType = 'openai' | 'anthropic' | 'gemini' | 'vertexai' | 'vllm' | 'ramalama' | 'custom';

interface ProviderTypeInfo {
  type: ProviderType;
  name: string;
  description: string;
}

const PROVIDER_TYPES: ProviderTypeInfo[] = [
  { type: 'openai', name: 'OpenAI', description: 'GPT-4o, GPT-4, GPT-3.5 and other OpenAI models' },
  { type: 'anthropic', name: 'Anthropic', description: 'Claude Opus, Sonnet, and Haiku models' },
  { type: 'gemini', name: 'Google Gemini', description: 'Gemini models via API key (AI Studio)' },
  { type: 'vertexai', name: 'Google VertexAI', description: 'Gemini via Google Cloud with service account' },
  { type: 'vllm', name: 'vLLM', description: 'Self-hosted models via vLLM inference server' },
  { type: 'ramalama', name: 'ramalama', description: 'Local models via ramalama runtime' },
  { type: 'custom', name: 'Custom', description: 'Any OpenAI-compatible API endpoint' },
];

interface ProviderTypeStepProps {
  selected: ProviderType | null;
  onSelect: (type: ProviderType) => void;
}

export function ProviderTypeStep({ selected, onSelect }: ProviderTypeStepProps): React.JSX.Element {
  return (
    <Gallery hasGutter minWidths={{ default: '250px' }}>
      {PROVIDER_TYPES.map((p) => (
        <GalleryItem key={p.type}>
          <Card
            isSelectable
            isSelected={selected === p.type}
          >
            <CardHeader
              selectableActions={{
                selectableActionId: `provider-${p.type}`,
                selectableActionAriaLabel: p.name,
                name: 'provider-type',
                variant: 'single',
                onChange: () => onSelect(p.type),
              }}
            >
              {p.name}
            </CardHeader>
            <CardBody>{p.description}</CardBody>
          </Card>
        </GalleryItem>
      ))}
    </Gallery>
  );
}
