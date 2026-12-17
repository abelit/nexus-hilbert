import { Select } from '@/components/ui/Select';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';

import type { TypeAttribute } from '../api/citype';
import { choiceOptions } from '../lib/choice-labels';
import { displayValue } from '../lib/valuetype';

type Props = {
  id: string;
  attribute: Pick<TypeAttribute, 'is_choice' | 'is_list' | 'choice_value'>;
  value: unknown;
  onChange(next: unknown): void;
  disabled?: boolean;
  required?: boolean;
  placeholder?: string;
  'aria-label'?: string;
  'aria-describedby'?: string;
  'aria-invalid'?: boolean;
  className?: string;
};

// A CHOICE FIELD EDITS ITS STORED CODE, NOT ITS LABEL. The options come from the
// attribute's configured choice values; the select shows option.label and emits
// choice.value, so search, uniqueness and integrations keep reading the same
// value the backend stored. Values no longer in the configuration stay selectable
// so editing an old instance never silently rewrites them.
export function ChoiceControl({
  id,
  attribute,
  value,
  onChange,
  disabled = false,
  required = false,
  placeholder,
  'aria-label': ariaLabel,
  'aria-describedby': ariaDescribedBy,
  'aria-invalid': ariaInvalid,
  className,
}: Props) {
  const { tr } = useI18n();
  const label = ariaLabel ?? placeholder;
  const emptyLabel = tr('未设置', 'Not set');

  if (attribute.is_list) {
    const items = Array.isArray(value)
      ? value
      : value === null || value === undefined || value === ''
        ? []
        : [value];
    const replace = (index: number, next: unknown) => {
      const copy = [...items];
      copy[index] = next;
      onChange(copy);
    };
    const remove = (index: number) => {
      onChange(items.filter((_, position) => position !== index));
    };

    return (
      <div className={cn('flex flex-col gap-1.5', className)}>
        {items.map((item, index) => (
          <div key={index} className="flex items-center gap-1.5">
            <Select
              id={index === 0 ? id : `${id}-${index}`}
              aria-label={label ? `${label} ${index + 1}` : undefined}
              aria-describedby={index === 0 ? ariaDescribedBy : undefined}
              value={displayValue(item)}
              onValueChange={(next) => replace(index, next === '' ? null : next)}
              options={choiceOptions(attribute, {
                includeEmpty: !required,
                emptyLabel,
                includeCurrent: item,
              })}
              disabled={disabled}
              placeholder={placeholder}
              className="min-w-0 flex-1"
            />
            <button
              type="button"
              onClick={() => remove(index)}
              disabled={disabled}
              aria-label={tr('删除这个值', 'Remove this value')}
              className="shrink-0 rounded px-1.5 py-1 text-xs text-text-faint hover:text-red-400 disabled:cursor-not-allowed disabled:opacity-50"
            >
              ×
            </button>
          </div>
        ))}
        <button
          type="button"
          onClick={() => onChange([...items, null])}
          disabled={disabled}
          className="self-start rounded px-1 py-0.5 text-xs text-indigo-400 hover:text-indigo-300 disabled:cursor-not-allowed disabled:opacity-50"
        >
          + {tr('添加一个值', 'Add a value')}
        </button>
        {items.length > 1 && (
          <span className="text-[10px] text-text-faint">
            {tr(`共 ${items.length} 个值`, `${items.length} values`)}
          </span>
        )}
      </div>
    );
  }

  return (
    <Select
      id={id}
      aria-label={label}
      aria-describedby={ariaDescribedBy}
      value={displayValue(value)}
      onValueChange={(next) => onChange(next === '' ? null : next)}
      options={choiceOptions(attribute, {
        includeEmpty: !required,
        emptyLabel,
        includeCurrent: value,
      })}
      disabled={disabled}
      required={required}
      placeholder={placeholder}
      className={className}
    />
  );
}
