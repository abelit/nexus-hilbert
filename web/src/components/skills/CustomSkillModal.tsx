import { useCallback, useEffect, useState } from 'react';
import { dump } from 'js-yaml';
import { Loader2 } from 'lucide-react';
import { Modal } from '@/components/Modal';
import { Button, Input, Label, Tabs, TabsContent, TabsList, TabsTrigger, Textarea } from '@/components/ui';
import { ApiError } from '@/api/client';
import {
  createCustomSkill,
  getCustomSkill,
  updateCustomSkill,
  type CustomSkillInput,
} from '@/api/skills';
import { useI18n } from '@/i18n/locale';

type Props = {
  open: boolean;
  mode: 'create' | 'edit';
  name?: string;
  onClose(): void;
  onSaved(): void;
};

type FormMode = 'form' | 'raw';

function parseKeywords(raw: string): string[] {
  return raw
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function buildTemplate(
  name: string,
  description: string,
  whenToUse: string,
  activationMode: 'always' | 'keyword',
  keywordsText: string,
  body: string,
): string {
  const frontmatter: Record<string, unknown> = {
    name: name.trim() || 'skill_name',
    description: description.trim() || 'skill description',
  };
  if (whenToUse.trim()) frontmatter.when_to_use = whenToUse.trim();
  const keywords = parseKeywords(keywordsText);
  frontmatter.activation = {
    mode: activationMode,
    ...(keywords.length > 0 ? { keywords } : {}),
  };
  let content = body.replace(/^\n+/, '');
  if (!content) content = '# Skill';
  if (!content.endsWith('\n')) content += '\n';
  return `---\n${dump(frontmatter, { lineWidth: -1 })}---\n\n${content}`;
}

export function CustomSkillModal({ open, mode, name, onClose, onSaved }: Props) {
  const { tr } = useI18n();
  const [tab, setTab] = useState<FormMode>('form');
  const [skillName, setSkillName] = useState('');
  const [description, setDescription] = useState('');
  const [whenToUse, setWhenToUse] = useState('');
  const [activationMode, setActivationMode] = useState<'always' | 'keyword'>('always');
  const [keywordsText, setKeywordsText] = useState('');
  const [body, setBody] = useState('');
  const [rawContent, setRawContent] = useState('');
  const [rawDirty, setRawDirty] = useState(false);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setTab('form');
    setErr(null);
    setSaving(false);
    setSkillName(name ?? '');
    setDescription('');
    setWhenToUse('');
    setActivationMode('always');
    setKeywordsText('');
    setBody('');
    setRawContent('');
    setRawDirty(false);
    if (mode !== 'edit' || !name) return;
    let cancelled = false;
    setLoading(true);
    getCustomSkill(name)
      .then((view) => {
        if (cancelled) return;
        setSkillName(view.name || name);
        setDescription(view.description ?? '');
        setWhenToUse(view.when_to_use ?? '');
        setActivationMode(view.activation?.mode === 'keyword' ? 'keyword' : 'always');
        setKeywordsText((view.activation?.keywords ?? []).join(', '));
        setBody(view.body ?? '');
        setRawContent(view.content ?? '');
        setRawDirty(false);
      })
      .catch((e) => {
        if (!cancelled) setErr(e instanceof ApiError ? e.message : (e as Error).message);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, mode, name]);

  const switchTab = useCallback(
    (next: string) => {
      const nextTab = next === 'raw' ? 'raw' : 'form';
      if (nextTab === 'raw' && mode === 'create' && !rawDirty) {
        setRawContent(buildTemplate(skillName, description, whenToUse, activationMode, keywordsText, body));
      }
      setTab(nextTab);
    },
    [mode, rawDirty, skillName, description, whenToUse, activationMode, keywordsText, body],
  );

  useEffect(() => {
    if (mode === 'create' && tab === 'raw' && !rawDirty) {
      setRawContent(buildTemplate(skillName, description, whenToUse, activationMode, keywordsText, body));
    }
  }, [mode, tab, rawDirty, skillName, description, whenToUse, activationMode, keywordsText, body]);

  const save = async () => {
    if (saving) return;
    const trimmedName = skillName.trim();
    if (!trimmedName) {
      setErr(tr('请填写名称', 'Name is required'));
      return;
    }
    setSaving(true);
    setErr(null);
    try {
      if (tab === 'raw') {
        if (mode === 'create') {
          await createCustomSkill({ name: trimmedName, content: rawContent });
        } else {
          await updateCustomSkill(trimmedName, { content: rawContent });
        }
      } else {
        const input: CustomSkillInput = {
          name: trimmedName,
          description: description.trim(),
          when_to_use: whenToUse.trim() || undefined,
          activation: {
            mode: activationMode,
            keywords: parseKeywords(keywordsText),
          },
          body,
        };
        if (mode === 'create') {
          await createCustomSkill(input);
        } else {
          await updateCustomSkill(trimmedName, input);
        }
      }
      onSaved();
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={onClose}
      size="xl"
      title={mode === 'create' ? tr('新建技能', 'New skill') : tr(`编辑技能 ${name ?? ''}`, `Edit skill ${name ?? ''}`)}
    >
      <div className="space-y-4">
        <div>
          <Label htmlFor="custom-skill-name" className="mb-1 block text-[11px] text-zinc-400">
            {tr('名称', 'Name')}
          </Label>
          <Input
            id="custom-skill-name"
            value={skillName}
            onChange={(e) => setSkillName(e.target.value)}
            disabled={mode === 'edit' || loading || saving}
            placeholder="my_skill"
            className="w-full font-mono"
          />
        </div>

        <Tabs value={tab} onValueChange={switchTab} className="contents">
          <TabsList className="flex items-center gap-1">
            <TabsTrigger value="form">{tr('表单', 'Form')}</TabsTrigger>
            <TabsTrigger value="raw">{tr('高级 Markdown', 'Advanced Markdown')}</TabsTrigger>
          </TabsList>
          <TabsContent value="form" className="mt-3 space-y-3">
            <div>
              <Label htmlFor="custom-skill-description" className="mb-1 block text-[11px] text-zinc-400">
                {tr('描述', 'Description')}
              </Label>
              <Input
                id="custom-skill-description"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                disabled={loading || saving}
                placeholder={tr('一句话说明这个技能做什么', 'One-line description of what this skill does')}
                className="w-full"
              />
            </div>
            <div>
              <Label htmlFor="custom-skill-when" className="mb-1 block text-[11px] text-zinc-400">
                {tr('适用场景', 'When to use')}
              </Label>
              <Input
                id="custom-skill-when"
                value={whenToUse}
                onChange={(e) => setWhenToUse(e.target.value)}
                disabled={loading || saving}
                className="w-full"
              />
            </div>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-[160px_1fr]">
              <div>
                <Label htmlFor="custom-skill-activation" className="mb-1 block text-[11px] text-zinc-400">
                  {tr('激活模式', 'Activation mode')}
                </Label>
                <select
                  id="custom-skill-activation"
                  value={activationMode}
                  onChange={(e) => setActivationMode(e.target.value === 'keyword' ? 'keyword' : 'always')}
                  disabled={loading || saving}
                  className="og-input w-full"
                >
                  <option value="always">{tr('always（总是）', 'always')}</option>
                  <option value="keyword">{tr('keyword（关键词）', 'keyword')}</option>
                </select>
              </div>
              <div>
                <Label htmlFor="custom-skill-keywords" className="mb-1 block text-[11px] text-zinc-400">
                  {tr('关键词', 'Keywords')}
                </Label>
                <Input
                  id="custom-skill-keywords"
                  value={keywordsText}
                  onChange={(e) => setKeywordsText(e.target.value)}
                  disabled={loading || saving}
                  placeholder={tr('逗号或换行分隔', 'Comma or newline separated')}
                  className="w-full"
                />
              </div>
            </div>
            <div>
              <Label htmlFor="custom-skill-body" className="mb-1 block text-[11px] text-zinc-400">
                {tr('正文', 'Body')}
              </Label>
              <Textarea
                id="custom-skill-body"
                value={body}
                onChange={(e) => setBody(e.target.value)}
                disabled={loading || saving}
                rows={12}
                placeholder={tr('Markdown 技能说明…', 'Markdown skill instructions…')}
                className="w-full font-mono text-xs"
              />
            </div>
          </TabsContent>
          <TabsContent value="raw" className="mt-3">
            <Label htmlFor="custom-skill-raw" className="mb-1 block text-[11px] text-zinc-400">
              {tr('SKILL.md', 'SKILL.md')}
            </Label>
            <Textarea
              id="custom-skill-raw"
              value={rawContent}
              onChange={(e) => {
                setRawContent(e.target.value);
                setRawDirty(true);
              }}
              disabled={loading || saving}
              rows={18}
              placeholder="---\nname: my_skill\ndescription: ...\n---\n\n# ..."
              className="w-full font-mono text-xs"
            />
          </TabsContent>
        </Tabs>

        {loading && (
          <div className="flex items-center gap-1.5 text-xs text-zinc-500">
            <Loader2 size={12} className="animate-spin" />
            {tr('加载中…', 'Loading…')}
          </div>
        )}
        {err && (
          <div role="alert" className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-xs text-red-300">
            {err}
          </div>
        )}
        <div className="flex items-center justify-end gap-2 border-t border-zinc-800 pt-3">
          <Button variant="outline" onClick={onClose} disabled={saving}>
            {tr('取消', 'Cancel')}
          </Button>
          <Button variant="primary" onClick={() => void save()} disabled={saving || loading}>
            {saving && <Loader2 size={12} className="animate-spin" />}
            {tr('保存', 'Save')}
          </Button>
        </div>
      </div>
    </Modal>
  );
}
