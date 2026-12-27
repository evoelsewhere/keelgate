'use client';

/**
 * @tier 3: factories-owned, with one more consumer: the agents area, where an agent is made in a factory or moved to
 * another one. Every factory is named. One that comes from a repository takes its agents from there, so it cannot be chosen.
 */

import { NativeSelect } from '@keelgate/hades';
import { GENERAL_FACTORY, type Factory } from '@keelgate/shared/api';

export interface FactorySelectProps {
  id?: string;
  factories: readonly Factory[];
  value: string;
  onChange: (id: string) => void;
  disabled?: boolean;
  /** The first line while nothing is chosen. Without it a factory is always chosen. */
  placeholder?: string;
  /** Not offered: the factory the agent is in. */
  except?: string;
}

export function FactorySelect({
  id,
  factories,
  value,
  onChange,
  disabled = false,
  placeholder,
  except,
}: FactorySelectProps) {
  const named = factories
    .filter((f) => !f.general && f.id !== except)
    .sort((a, b) => a.name.localeCompare(b.name));
  const ours = named.filter((f) => !f.import);
  const imported = named.filter((f) => f.import);
  // One that is not in the list, as while the list is read, is not shown as General.
  const unknown = value !== '' && value !== GENERAL_FACTORY && !named.some((f) => f.id === value);
  return (
    <NativeSelect
      {...(id && { id })}
      value={value}
      disabled={disabled}
      onChange={(e) => onChange(e.target.value)}
    >
      {placeholder && <option value="">{placeholder}</option>}
      {except !== GENERAL_FACTORY && <option value={GENERAL_FACTORY}>General</option>}
      {unknown && <option value={value}>The chosen factory</option>}
      {ours.map((f) => (
        <option key={f.id} value={f.id}>
          {f.name}
        </option>
      ))}
      {imported.map((f) => (
        <option key={f.id} value={f.id} disabled>
          {f.name} (from a repository)
        </option>
      ))}
    </NativeSelect>
  );
}
