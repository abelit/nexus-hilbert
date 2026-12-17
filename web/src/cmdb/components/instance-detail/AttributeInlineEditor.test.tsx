import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import type { TypeAttribute } from '../../api/citype';
import { selectOption } from '../../../test/select-option';
import { AttributeInlineEditor } from './AttributeInlineEditor';

const booleanAttribute = {
  id: 302,
  name: 'mon_enabled',
  alias: '启用监控',
  value_type: '7',
  is_bool: true,
  is_choice: false,
  is_list: false,
  is_password: false,
  is_reference: false,
  is_computed: false,
  is_required: false,
  order: 1,
  default_show: true,
  inherited: false,
} as TypeAttribute;

describe('the inline attribute editor', () => {
  it('saves a boolean as soon as the switch changes', async () => {
    const user = userEvent.setup();
    const onSave = vi.fn().mockResolvedValue(undefined);
    const onDone = vi.fn();
    render(
      <AttributeInlineEditor
        attribute={booleanAttribute}
        value={false}
        models={[]}
        labels={new Map()}
        onSave={onSave}
        onDone={onDone}
        onCancel={() => undefined}
      />,
    );

    await act(async () => {
      await user.click(screen.getByRole('switch'));
    });

    await waitFor(() => expect(onSave).toHaveBeenCalledWith(true));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByText('保存中…')).not.toBeInTheDocument());
  });

  it('edits a multi-valued choice with selects and saves on blur', async () => {
    const user = userEvent.setup();
    const onSave = vi.fn().mockResolvedValue(undefined);
    const onDone = vi.fn();
    const choiceAttribute = {
      ...booleanAttribute,
      id: 303,
      name: 'environment',
      alias: '环境',
      value_type: '2',
      is_bool: false,
      is_choice: true,
      is_list: true,
      choice_value: [
        { value: 'prod', option: { label: '生产' } },
        { value: 'dev', option: { label: '研发' } },
      ],
    } as TypeAttribute;
    render(
      <AttributeInlineEditor
        attribute={choiceAttribute}
        value={['prod']}
        models={[]}
        labels={new Map()}
        onSave={onSave}
        onDone={onDone}
        onCancel={() => undefined}
      />,
    );

    const trigger = screen.getByRole('combobox', { name: '环境 1' });
    expect(trigger).toHaveTextContent('生产');
    await selectOption(trigger, '研发');
    expect(onSave).not.toHaveBeenCalled();
    fireEvent.blur(trigger, { relatedTarget: null });
    await waitFor(() => expect(onSave).toHaveBeenCalledWith(['dev']));
  });
});
