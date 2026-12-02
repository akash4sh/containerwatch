import { Box } from 'lucide-react';

export function Brand({ compact = false }: { compact?: boolean }) {
  return (
    <span className="brand">
      <span className="brand-mark">
        <Box size={22} strokeWidth={2.1} aria-hidden="true" />
      </span>
      <span className={compact ? 'sr-only' : 'brand-name'}>ContainerWatch</span>
    </span>
  );
}
