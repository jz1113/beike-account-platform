type GenerationPromptMedia = 'image' | 'video';

export interface GenerationPromptEntry {
  id: string;
  title: string;
  prompt: string;
  mediaType: GenerationPromptMedia;
  aspect?: string;
  duration?: number;
  issue?: string;
  defaultTitleNumber?: number;
}

export const GENERATION_BATCH_LIMIT = 30;
export const DEPENDENT_GENERATION_PROMPT_ISSUE = '此项依赖其他生成结果，请先补齐成品参考素材并移除依赖描述。';
export const GENERATION_MEDIA_CONCURRENCY_DEFAULT = 3;
export const GENERATION_MEDIA_CONCURRENCY_MAX = 6;

export function normalizeGenerationMediaConcurrency(value: number): number {
  return Number.isFinite(value)
    ? Math.min(GENERATION_MEDIA_CONCURRENCY_MAX, Math.max(1, Math.trunc(value)))
    : GENERATION_MEDIA_CONCURRENCY_DEFAULT;
}

/** Stable content fingerprint for source versions, never used as an authorization token. */
export function promptFingerprint(text: string): string {
  let hash = 2166136261;
  for (let i = 0; i < text.length; i += 1) hash = Math.imul(hash ^ text.charCodeAt(i), 16777619);
  return (hash >>> 0).toString(36);
}

const KNOWN_PROMPT_ASPECTS = new Set([
  '1:1', '1:4', '1:8', '2:3', '3:2', '3:4', '4:1', '4:3', '4:5', '5:4', '8:1', '9:16', '16:9', '21:9',
]);

function aspectFrom(text: string): string | undefined {
  const explicit = text.match(/(?:--ar\s+|(?:比例|宽高比|纵横比|画幅|横向|纵向|横版|竖版|横屏|竖屏)\s*[：:]?\s*)(\d{1,2})\s*[:：]\s*(\d{1,2})(?!\d)/im);
  if (explicit && Number(explicit[1]) > 0 && Number(explicit[2]) > 0) {
    const candidate = `${Number(explicit[1])}:${Number(explicit[2])}`;
    if (KNOWN_PROMPT_ASPECTS.has(candidate)) return candidate;
  }
  for (const match of text.matchAll(/(?:^|[\s，,。；;、（(])(\d{1,2})\s*[:：]\s*(\d{1,2})(?!\d)/gm)) {
    const candidate = `${Number(match[1])}:${Number(match[2])}`;
    if (KNOWN_PROMPT_ASPECTS.has(candidate)) return candidate;
  }
  const pixels = text.match(/\b(\d{3,5})\s*[x×＊*]\s*(\d{3,5})\b/i);
  if (!pixels) return undefined;
  const a = Number(pixels[1]); const b = Number(pixels[2]);
  if (!a || !b) return undefined;
  const gcd = (x: number, y: number): number => y ? gcd(y, x % y) : x;
  const divisor = gcd(a, b);
  const exact = `${a / divisor}:${b / divisor}`;
  if (KNOWN_PROMPT_ASPECTS.has(exact)) return exact;
  let best = '3:4'; let bestGap = Number.POSITIVE_INFINITY;
  for (const ratio of KNOWN_PROMPT_ASPECTS) {
    const [rw, rh] = ratio.split(':').map(Number);
    const gap = Math.abs(Math.log((a / b) / (rw / rh)));
    if (gap < bestGap) { bestGap = gap; best = ratio; }
  }
  return best;
}

const SHOT_OR_SOURCE = /(?:源|原始?|参考|输入)(?:视频|素材|片段|片|图(?:片)?)|素材(?:的)?(?:时长|比例|宽高比|画幅)|(?:第[一二三四五六七八九十\d]+(?:个)?|单个?|分)镜(?:头)?|镜头\s*(?:[一二三四五六七八九十\d]+|(?:的)?(?:时长|比例|宽高比|画幅))|\b(?:shot|source|reference|input)\b/i;
const LOCAL_FORMAT = /时长|比例|宽高比|画幅|\d+\s*(?:秒|[:：x×]\s*\d)|\b(?:duration|aspect|seconds?)\b/i;
const OUTPUT_FIELD = /(?:成片|输出|目标)(?:总?时长|画幅|宽高比|比例)|(?:^|\s)(?:output|target|total)\s+(?:duration|aspect\s*ratio)/i;
const SECONDS_AFTER_LABEL = '\\s*(?:严格(?:为|控制在)|控制在|为|是)?\\s*[：:=]?\\s*(?:大约|约)?\\s*(\\d+(?:\\.\\d+)?)';
const OUTPUT_DURATION = new RegExp('(?:总时长|(?:成片|输出|目标)时长|(?:output|target|total)\\s+duration)' + SECONDS_AFTER_LABEL, 'i');
const DURATION_VALUE = new RegExp('(?:时长|duration)' + SECONDS_AFTER_LABEL, 'i');

/** Only inspect output prose for inferred settings. The full prompt is still sent to the model. */
function videoSpecificationText(text: string): string {
  return text.split(/[。\n；;]|\.(?=\s+[a-z])/i).map(sentence => {
    let inShotOrSource = false;
    return sentence.split(/[，,、]/).map(clause => {
      const subject = SHOT_OR_SOURCE.exec(clause);
      const output = clause.search(OUTPUT_FIELD);
      if (subject) {
        const local = subject.index;
        const heading = clause.trim().replace(/[:：]$/, '') === subject[0];
        if (!heading && !LOCAL_FORMAT.test(clause.slice(local)) && !/镜头\s*[一二三四五六七八九十\d]|第.+镜/.test(subject[0])) {
          return clause;
        }
        inShotOrSource = output <= local;
        return clause.slice(0, local) + (inShotOrSource ? '' : clause.slice(output));
      }
      if (output >= 0 || /^\s*(?:视频总?时长|总时长|视频画幅)/.test(clause)) inShotOrSource = false;
      return inShotOrSource ? '' : clause;
    }).join('，');
  }).join('\n');
}

function videoPromptParameters(prompt: string, heading: string) {
  const text = videoSpecificationText(prompt);
  const duration = prompt.match(/(?:^|\s)--dur(?:ation)?[=\s]+(-?\d+(?:\.\d+)?)\b/i)
    || text.match(OUTPUT_DURATION)
    || text.match(DURATION_VALUE)
    || text.match(/^(?:请)?(?:(?:制作|生成|创作|拍摄)(?:一条|一段|一个)?|一条|一段)?\s*(?:大约|约)?\s*(\d+(?:\.\d+)?)\s*秒(?=[、，,\s]|的?(?:视频|短片|影片)|竖|横|$)/m)
    || text.match(/\b(?:create|generate|make)\s+(?:an?\s+)?(\d+(?:\.\d+)?)[ -]+seconds?\s+(?:video|clip|film)\b/i);
  const ratio = prompt.match(/(?:^|\s)--(?:ar|rt|aspect-ratio)[=\s]+(\d{1,5})\s*[:：]\s*(\d{1,5})(?!\d)/i)
    || text.match(/(?:(?:成片|目标|输出|视频)(?:画幅(?:比(?:例)?)?|宽高比|比例)|(?:output\s+)?aspect\s*ratio)\s*(?:为|是|[：:=])?\s*(\d{1,5})\s*[:：]\s*(\d{1,5})(?!\d)/i);
  const explicitAspect = ratio && Number(ratio[2]) > 0 ? [...KNOWN_PROMPT_ASPECTS].find(item => {
    const [width, height] = item.split(':').map(Number);
    return Number(ratio[1]) * height === Number(ratio[2]) * width;
  }) : undefined;
  return { aspect: explicitAspect ?? aspectFrom(text + '\n' + videoSpecificationText(heading)), duration: duration ? Number(duration[1]) : undefined };
}

export function generationPromptParameters(prompt: string, mediaType: GenerationPromptMedia, heading = '') {
  const dependent = /(?:使用|引用|基于|等待|采用|以).{0,12}(?:上(?:面|述|一)[^\n]{0,8}(?:生成|成品)|第\s*\d+\s*(?:项|张).{0,8}(?:生成结果|成品))/.test(prompt);
  const issue = dependent ? DEPENDENT_GENERATION_PROMPT_ISSUE : undefined;
  if (mediaType === 'video') return { ...videoPromptParameters(prompt, heading), issue };
  const duration = prompt.match(DURATION_VALUE);
  return { aspect: aspectFrom(prompt + '\n' + heading), duration: duration ? Number(duration[1]) : undefined, issue };
}

/** @internal 仅供单测使用 */
export function isGenerationPrompt(code: string, lang = '', heading = ''): GenerationPromptMedia | undefined {
  if (/^(?:image-prompt|image_prompt|image)$/i.test(lang)) return 'image';
  if (/^(?:video-prompt|video_prompt|video)$/i.test(lang)) return 'video';
  if (!/^(?:text|txt|plaintext|plain|prompt|markdown|md)?$/i.test(lang)) return undefined;
  if (/(?:视频|video)\s*(?:[\d一二三四五六七八九十]+|[：:]|$)/i.test(heading) && !/(?:封面|首帧图|尾帧图)/.test(heading)) return 'video';
  if (/(?:视频|video|运镜|镜头运动|时间轴|口播|首尾帧|镜头\s*\d).*?(?:提示词|prompt)|(?:视频|video)提示词/i.test(heading)
    || /(?:视频时长|总时长|生成.{0,8}视频|镜头从|运镜|推镜|跟拍|时间轴|\d+(?:\.\d+)?\s*[-–—~～]\s*\d+(?:\.\d+)?\s*[秒s]|(?:^|\s)--dur(?:ation)?[=\s]+\d)/i.test(code)) return 'video';
  if (/生图|绘图|图片提示词|封面|海报|插画|画面提示词/i.test(heading)
    || /--ar\s+\d+:\d+|特写|抓拍|原相机|实拍|光影|景深|质感|构图|字体|背景色|[@＠]\s*(?:图片|图)\s*\d|\d+\s*[:：]\s*\d+\s*(?:竖版|横版)/i.test(code)) return 'image';
  return undefined;
}

/** Only closed deliverable blocks are executable. Repeated text is intentionally not deduplicated. */
export function extractGenerationPrompts(content: string): GenerationPromptEntry[] {
  const entries: GenerationPromptEntry[] = [];
  let heading = ''; let context = ''; let excluded = false; let excludedDepth = 0;
  let fence: string | undefined; let lang = ''; let lines: string[] = [];
  let blockHeading = ''; let blockContext = ''; let blockExcluded = false;
  for (const line of content.split('\n')) {
    const marker = line.trim().match(/^(`{3,}|~{3,})([^`]*)$/);
    if (marker) {
      if (!fence) {
        fence = marker[1]; lang = marker[2].trim(); lines = [];
        blockHeading = heading; blockContext = context; blockExcluded = excluded;
      } else if (marker[1][0] === fence[0] && marker[1].length >= fence.length && !marker[2].trim()) {
        let effectiveLang = lang;
        let promptLines = lines;
        if (!effectiveLang && promptLines.length > 1 && /^(?:image[-_]prompt|video[-_]prompt)$/i.test(promptLines[0].trim())) {
          effectiveLang = promptLines[0].trim();
          promptLines = promptLines.slice(1);
        }
        const prompt = promptLines.join('\n').trim();
        const mediaType = isGenerationPrompt(prompt, effectiveLang, `${blockHeading}\n${blockContext}`);
        if (prompt && mediaType && !blockExcluded) {
          const ordinal = entries.length + 1;
          entries.push({
            id: `prompt-${ordinal}-${promptFingerprint(`${mediaType}\n${prompt}`)}`,
            title: blockHeading || `${mediaType === 'video' ? '视频' : '图片'} ${ordinal}`,
            ...(!blockHeading && { defaultTitleNumber: ordinal }),
            prompt, mediaType, ...generationPromptParameters(prompt, mediaType, blockHeading),
          });
        }
        fence = undefined; lines = [];
      } else lines.push(line);
      continue;
    }
    if (fence) { lines.push(line); continue; }
    const label = line.replace(/^\s*#{1,6}\s*|\*\*/g, '').trim();
    if (!label) continue;
    if (/^\s*#{1,6}\s|^\s*(?:[一二三四五六七八九十]+[、.．]|\d{1,2}[、.．)）\s])|第\s*[\d一二三四五六七八九十]+\s*[张页项]/.test(line)) {
      const depth = line.match(/^\s*(#{1,6})\s/)?.[1].length;
      if (depth && depth <= excludedDepth) excludedDepth = 0;
      const excludedLabel = /负面|反例|示例|旧版|不要使用|关键词汇总/.test(label);
      if (excludedLabel && depth) excludedDepth = depth;
      heading = label.slice(0, 160); context = label;
      excluded = excludedDepth > 0 || excludedLabel;
    } else {
      context = label.slice(0, 240);
      if (/^(?:负面提示词|负面词|反例|示例|旧版|不要使用)/.test(label)) excluded = true;
      else if (!excludedDepth && /^(?:生图|绘图|图片|视频|正向).{0,8}提示词|^(?:image|video)[ -]?prompt/i.test(label)) excluded = false;
    }
  }
  return entries;
}
