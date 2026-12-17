import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { TypeAttribute } from '../api/citype';
import { selectOption } from '../../test/select-option';
import { ChoiceControl } from './ChoiceControl';

beforeEach(() => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
});

const choiceAttribute = (extra: Partial<TypeAttribute> = {}): TypeAttribute =>
  ({
    id: 20,
    name: 'environment',
    alias: '环境',
    value_type: '2',
    is_choice: true,
    is_list: false,
    is_unique: false,
    is_index: true,
    is_link: false,
    is_password: false,
    is_sortable: false,
    is_dynamic: false,
    is_bool: false,
    is_file: false,
    is_reference: false,
    is_computed: false,
    has_compute_script: false,
    has_choice_web_hook: false,
    has_choice_other: false,
    is_indexed: true,
    storage_table: 'c_value_index_texts',
    is_required: false,
    order: 1,
    default_show: true,
    inherited: false,
    choice_value: [
      { value: 'prod', option: { label: '生产' } },
      { value: 'test', option: { label: '测试' } },
    ],
    ...extra,
  }) as TypeAttribute;

describe('the choice control', () => {
  it('shows the configured label and emits the stored value', async () => {
    const onChange = vi.fn();
    render(
      <ChoiceControl id="env" attribute={choiceAttribute()} value="prod" onChange={onChange} aria-label="环境" />,
    );

    const trigger = screen.getByRole('combobox', { name: '环境' });
    expect(trigger).toHaveTextContent('生产');
    expect(trigger).not.toHaveTextContent('prod');

    await selectOption(trigger, '测试');
    expect(onChange).toHaveBeenLastCalledWith('test');
  });

  it('offers an unset option for an optional field and clears to null', async () => {
    const onChange = vi.fn();
    render(
      <ChoiceControl id="env" attribute={choiceAttribute()} value="prod" onChange={onChange} aria-label="环境" />,
    );

    await selectOption(screen.getByRole('combobox', { name: '环境' }), '未设置');
    expect(onChange).toHaveBeenLastCalledWith(null);
  });

  it('keeps a value that is no longer configured selectable', async () => {
    const user = userEvent.setup();
    render(
      <ChoiceControl id="env" attribute={choiceAttribute()} value="legacy" onChange={() => undefined} aria-label="环境" />,
    );

    const trigger = screen.getByRole('combobox', { name: '环境' });
    expect(trigger).toHaveTextContent('legacy');
    await user.click(trigger);
    expect(await screen.findByRole('option', { name: 'legacy' })).toBeInTheDocument();
  });

  it('omits the unset option when the field is required', async () => {
    const user = userEvent.setup();
    render(
      <ChoiceControl
        id="env"
        attribute={choiceAttribute({ is_required: true })}
        value=""
        onChange={() => undefined}
        aria-label="环境"
      />,
    );

    await user.click(screen.getByRole('combobox', { name: '环境' }));
    expect(screen.queryByRole('option', { name: '未设置' })).not.toBeInTheDocument();
  });

  it('edits each value of a multi-valued choice with its own select', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(
      <ChoiceControl
        id="env"
        attribute={choiceAttribute({ is_list: true })}
        value={['prod', 'test']}
        onChange={onChange}
        aria-label="环境"
      />,
    );

    const triggers = screen.getAllByRole('combobox', { name: /^环境 \d+$/ });
    expect(triggers).toHaveLength(2);
    expect(triggers[0]).toHaveTextContent('生产');
    expect(triggers[1]).toHaveTextContent('测试');

    await selectOption(triggers[1], '生产');
    expect(onChange).toHaveBeenLastCalledWith(['prod', 'prod']);

    await user.click(screen.getAllByRole('button', { name: '删除这个值' })[0]);
    expect(onChange).toHaveBeenLastCalledWith(['test']);

    await user.click(screen.getByRole('button', { name: /添加一个值/ }));
    expect(onChange).toHaveBeenLastCalledWith(['prod', 'test', null]);
  });

  it('disables every control when the field is read-only', () => {
    render(
      <ChoiceControl
        id="env"
        attribute={choiceAttribute({ is_list: true })}
        value={['prod']}
        onChange={() => undefined}
        disabled
        aria-label="环境"
      />,
    );

    expect(screen.getByRole('combobox', { name: '环境 1' })).toBeDisabled();
    expect(screen.getByRole('button', { name: '删除这个值' })).toBeDisabled();
    expect(screen.getByRole('button', { name: /添加一个值/ })).toBeDisabled();
  });
});
