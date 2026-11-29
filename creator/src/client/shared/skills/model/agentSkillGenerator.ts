import type { Translator } from '@client/shared/i18n';
import { LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { formatYamlScalar } from './buildSkillFromStudio';
import { SKILL_GENRE_LABELS, type SkillDraftData, type SkillOutputGenre } from './skillTypes';
import type { SkillFileNode } from './skillFileTree';

export interface GeneratedSkillResult {
  files: SkillFileNode[];
  draft: SkillDraftData;
}

export function generateSkillFromIdea(rawIdea: string, t: Translator): GeneratedSkillResult {
  const idea = rawIdea.trim();
  if (!idea) {
    throw new LocalizedServiceError({ key: 'skills.studio.agentCreate.idea' });
  }

  const genres: SkillOutputGenre[] = [];
  if (/视频|短视频|动态|剪辑|镜头|分镜|mv|帧|動画|映像|동영상|영상|\b(?:videos?|shots?|storyboards?)\b/i.test(idea)) {
    genres.push('视频');
  }
  if (/图片|封面|海报|插画|壁纸|人像|绘图|白底|写真|原画|画像|イラスト|이미지|그림|\b(?:images?|photos?|posters?|illustrations?)\b/i.test(idea)) {
    genres.push('图片');
  }
  if (/音频|配乐|声音|tts|语音|配音|音声|音楽|오디오|음성|음악|\b(?:audio|music|sound|voice)\b/i.test(idea)) {
    genres.push('音频');
  }
  if (/文案|标题|脚本|表格|代码|文本|审核|プロンプト|文章|텍스트|문구|\b(?:text|copy|scripts?|prompts?|code)\b/i.test(idea)) {
    genres.push('文本');
  }
  if (genres.length === 0) {
    genres.push('图片', '视频');
  }

  const subject = idea.split(/\r?\n/, 1)[0].replace(/帮我做|想要一个|做一个|创建|生成|制作/g, '').trim() || idea;
  const titlePattern = t('skills.studio.agentCreate.template.title', { idea: '' });
  const title = t('skills.studio.agentCreate.template.title', { idea: subject.slice(0, 20 - titlePattern.length) });
  const slug = title.toLowerCase().replace(/[^\w\s-]/g, '').trim().replace(/\s+/g, '-') || `skill-${Date.now().toString().slice(-4)}`;
  const description = t('skills.studio.agentCreate.template.description', { idea }).slice(0, 50);
  const genreNames = genres.map(genre => t(SKILL_GENRE_LABELS[genre])).join(' / ');
  const body = t('skills.studio.agentCreate.template.body', { idea, genres: genreNames });
  const skillMdContent = `---\nname: ${slug}\ndescription: ${formatYamlScalar(description)}\n---\n\n# ${title}\n\n${body}\n`;
  const examplesMdContent = `# ${title}\n\n${t('skills.studio.agentCreate.template.examples')}\n`;

  const files: SkillFileNode[] = [
    {
      id: 'file-skill-md',
      name: 'SKILL.md',
      type: 'file',
      content: skillMdContent,
    },
    {
      id: 'file-examples-md',
      name: 'examples.md',
      type: 'file',
      content: examplesMdContent,
    },
  ];

  const draft: SkillDraftData = {
    title,
    description,
    genres,
    tags: [],
    defaultVideoModel: genres.includes('视频') ? 'doubao-seedance-2.5' : '',
    defaultImageModel: genres.includes('图片') ? 'doubao-seedream-5-0-260128' : '',
    coverUrl: '',
    showcaseUrls: [],
    promptGuide: t('skills.studio.agentCreate.template.promptGuide'),
    assetGuide: t('skills.studio.agentCreate.template.assetGuide'),
    isPublic: false,
  };

  return { files, draft };
}
