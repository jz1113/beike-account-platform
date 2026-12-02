import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createStore } from 'zustand/vanilla';
import { createAssistantSkillSlice } from './assistantSkillSlice';
import type { AppState } from './types';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';
import type { SkillLibrary } from '@shared/domain/skills/library';
import { loadSkillLibrary, saveSkillDocument, deleteSkillDocument } from '@client/shared/api/skillLibrary';

vi.mock('@client/shared/api/skillLibrary', () => ({
  loadSkillLibrary: vi.fn(), saveSkillDocument: vi.fn(), deleteSkillDocument: vi.fn(), announceSkillLibraryChange: vi.fn(),
}));

const vaultKey = 'azhuo_assistant_skills_vault';
const oldSkill: AssistantSkill = { id: 'old', name: '旧技能', description: '用途', prompt: '旧规则' };
const storedSkill: AssistantSkill = { ...oldSkill, libraryVersion: 'version-one' };
const library = (skill = storedSkill): SkillLibrary => ({ skills: [{ kind: 'assistant', content: skill }], hiddenOfficialRecipes: [] });
const store = () => createStore<AppState>()((...args) => ({ ...createAssistantSkillSlice(...args) } as AppState));
let storage: Map<string, string>;

beforeEach(() => {
  vi.resetAllMocks();
  storage = new Map([[vaultKey, JSON.stringify([oldSkill])], ['beike.skills.favorites', '{broken']]);
  vi.stubGlobal('window', {});
  vi.stubGlobal('localStorage', { getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => storage.set(key, value), removeItem: (key: string) => storage.delete(key) });
  vi.mocked(loadSkillLibrary).mockResolvedValue(library());
});
afterEach(() => vi.unstubAllGlobals());

describe('server skill library state', () => {
  it('does not reactivate a retired builtin snapshot while keeping imported user skills available', () => {
    const state=store();
    state.setState({activeAssistantSkillId:'retired',activeAssistantSkillSnapshot:{...oldSkill,id:'retired',isBuiltin:true}});
    expect(state.getState().getActiveAssistantSkill()).toBeNull();
    state.setState({activeAssistantSkillId:'old',activeAssistantSkillSnapshot:oldSkill});
    expect(state.getState().getActiveAssistantSkill()).toEqual(oldSkill);
  });
  it('imports the legacy source deterministically without changing its original or activating a skill', async () => {
    const state = store();
    storage.set(vaultKey, JSON.stringify([{ ...oldSkill, isBuiltin: true, prompt: '旧内置规则' }, oldSkill]));
    const original = storage.get(vaultKey);
    await state.getState().refreshAssistantSkills();
    await state.getState().refreshAssistantSkills();
    const calls = vi.mocked(loadSkillLibrary).mock.calls;
    expect(calls[0][0]).toHaveLength(1);
    expect(calls[0][0]?.[0]).toMatchObject({ id: oldSkill.id, prompt: oldSkill.prompt, isBuiltin: false });
    expect(calls[0][0]).toEqual(calls[1][0]);
    expect(storage.get(vaultKey)).toBe(original);
    expect(state.getState().assistantCustomSkills).toEqual([storedSkill]);
    expect(state.getState().activeAssistantSkillId).toBeNull();
  });

  it('keeps the current record and selection on failed writes and uses the editor version for updates', async () => {
    const state = store();
    await state.getState().refreshAssistantSkills();
    state.getState().setActiveAssistantSkillId('old');
    vi.mocked(saveSkillDocument).mockRejectedValue(new Error('版本冲突'));
    await expect(state.getState().updateAssistantSkill('old', { prompt: '待保存', libraryVersion: 'editor-version' })).rejects.toThrow('版本冲突');
    expect(vi.mocked(saveSkillDocument).mock.calls[0][0].libraryVersion).toBe('editor-version');
    expect(state.getState().assistantCustomSkills).toEqual([storedSkill]);
    expect(state.getState().activeAssistantSkillId).toBe('old');
    vi.mocked(deleteSkillDocument).mockRejectedValue(new Error('网络失败'));
    await expect(state.getState().deleteAssistantSkill('old')).rejects.toThrow('网络失败');
    expect(state.getState().assistantCustomSkills).toEqual([storedSkill]);
  });

  it('saves a new skill only after server success and leaves the current selection unchanged', async () => {
    const state = store();
    await state.getState().refreshAssistantSkills();
    state.getState().setActiveAssistantSkillId('old');
    const next = { ...storedSkill, id: 'new', name: '新技能', libraryVersion: 'new-version' };
    vi.mocked(saveSkillDocument).mockResolvedValue(next);
    await state.getState().addAssistantSkill(next);
    expect(state.getState().assistantCustomSkills[0]).toEqual(next);
    expect(state.getState().activeAssistantSkillId).toBe('old');
    expect(JSON.parse(storage.get(vaultKey)!)).toEqual([oldSkill]);
  });

  it('ignores a slow refresh that completed after a successful save', async () => {
    const state = store();
    await state.getState().refreshAssistantSkills();
    let resolve: (value: SkillLibrary) => void = () => {};
    vi.mocked(loadSkillLibrary).mockImplementationOnce(() => new Promise(done => { resolve = done; }));
    const slowRefresh = state.getState().refreshAssistantSkills();
    const next = { ...storedSkill, prompt: '新规则', libraryVersion: 'version-two' };
    vi.mocked(saveSkillDocument).mockResolvedValue(next);
    await state.getState().updateAssistantSkill('old', next);
    state.getState().setActiveAssistantSkillId('old');
    vi.mocked(saveSkillDocument).mockResolvedValue({ ...next, prompt: '再次修订' });
    await state.getState().updateAssistantSkill('old', { prompt: '再次修订' });
    expect(state.getState().getActiveAssistantSkill()?.prompt).toBe('新规则');
    resolve(library());
    await slowRefresh;
    expect(state.getState().assistantCustomSkills[0].prompt).toBe('再次修订');
  });

  it('automatically switches quickAspectId and persisted image aspect to 16:9 when activating beike-character-three-view', () => {
    const state = store();
    state.setState({ quickAspectId: '3:4' });
    state.getState().setActiveAssistantSkillId('beike-character-three-view');
    expect(state.getState().activeAssistantSkillId).toBe('beike-character-three-view');
    expect(state.getState().quickAspectId).toBe('16:9');
    const savedPrefs = JSON.parse(storage.get('beike_prompt_bar_preferences_v1') || '{}');
    expect(savedPrefs.image?.aspect).toBe('16:9');
  });

  it('automatically switches quickAspectId and persisted image aspect to 16:9 when activating beike-item-multiview', () => {
    const state = store();
    state.setState({ quickAspectId: '3:4' });
    state.getState().setActiveAssistantSkillId('beike-item-multiview');
    expect(state.getState().activeAssistantSkillId).toBe('beike-item-multiview');
    expect(state.getState().quickAspectId).toBe('16:9');
    const savedPrefs = JSON.parse(storage.get('beike_prompt_bar_preferences_v1') || '{}');
    expect(savedPrefs.image?.aspect).toBe('16:9');
  });

  it('clears creationSkillOverrides when switching or clearing the active skill', () => {
    const state = store();
    state.getState().setActiveAssistantSkillId('beike-character-three-view');
    state.getState().setCreationSkillOverrides({ visualStyle: '日系动漫二次元' });
    expect(state.getState().creationSkillOverrides).toEqual({ visualStyle: '日系动漫二次元' });

    state.getState().setActiveAssistantSkillId('beike-character-three-view');
    expect(state.getState().creationSkillOverrides).toEqual({ visualStyle: '日系动漫二次元' });

    state.setState({ assistantCustomSkills: [{ id: 'custom-review', name: '我的审校', prompt: '核对素材', description: '审校' }] });
    state.getState().setActiveAssistantSkillId('custom-review');
    expect(state.getState().creationSkillOverrides).toEqual({});

    state.getState().setCreationSkillOverrides({ visualStyle: '3D 盲盒潮玩手办' });
    state.getState().setActiveAssistantSkillId(null);
    expect(state.getState().creationSkillOverrides).toEqual({});
  });
});
