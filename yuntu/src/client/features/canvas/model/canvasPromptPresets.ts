import { asRecord } from './studioNodeValues';
import { isBatchCover } from './coverDraftState';
import type { CanvasNode } from './types';

export function acceptsCanvasPromptPreset(target: CanvasNode, nodes: readonly CanvasNode[]) {
  if (target.type !== 'drawing') return false;
  const settings = asRecord(target.studioRaw?.settings);
  const required = Array.isArray(settings.beikeRequiredInputs) ? settings.beikeRequiredInputs : [];
  const sources = new Set([...(target.referenceNodeIds ?? []), ...required]);
  return !isBatchCover(settings) && !nodes.some(source =>
    sources.has(source.id) && (source.studioSubType === 'cover-prompt-writer' || asRecord(source.studioRaw?.settings).beikeCoverPromptWriter === true));
}

export type CanvasPromptCategory = 'storyboard' | 'design' | 'edit' | 'product' | 'quality' | 'camera' | 'motion' | 'audio';

export interface CanvasPromptTemplate {
  id: string;
  name: string;
  prompt: string;
}

interface CanvasPromptPreset extends CanvasPromptTemplate {
  category: CanvasPromptCategory;
  summary: string;
  aliases?: readonly string[];
}

const imagePresets: CanvasPromptPreset[] = [
  {
    id: 'narrative-storyboard-default', category: 'storyboard', name: '故事板', summary: '按剧情绘制连贯分镜',
    prompt: '根据剧情和参考素材，生成一张 2 行 3 列的故事板，从左到右、从上到下阅读。依次交代环境、人物目标、动作推进、变化、反应和结尾。用远景交代空间，中近景表现动作，必要时用特写突出关键信息。相邻镜头维持人物身份、服装、视线、运动方向和场景地标。每格一个清楚的镜头，等宽分隔，无文字、水印或编号。',
  },
  {
    id: 'blocking-storyboard-default', category: 'storyboard', name: '调度故事板', summary: '标出机位、走位和运动轨迹',
    prompt: '根据剧情绘制一张包含 4–6 格的导演调度草图。用简洁线稿画出主体、关键道具与空间地标，用箭头标明人物走位、视线或镜头移动，必要时用简短中文标注景别和机位。各格保持一致的空间布局和人物关系；同一条运动轴线上的方位应易于辨认。',
  },
  {
    id: 'storyboard-default', category: 'storyboard', name: '九宫格剧情分镜', summary: '把一个事件展开成九个连续镜头',
    aliases: ['分镜版'],
    prompt: '输出单张 3×3 的九宫格故事板，按从左到右、从上到下的顺序，用九个镜头表现同一事件的发展。每格推进一个动作或揭示一条信息，镜头之间保持角色身份、服装、地标、视线和运动方向连续。用景别变化区分信息层次，画格等大且互不重叠，无字幕、编号、水印。',
  },
  {
    id: 'grid-default', category: 'storyboard', name: '九宫格分镜脚本', summary: '按已有分镜稿逐格绘制',
    prompt: '把分镜脚本依照镜头顺序绘制成一张 3×3 九宫格，逐格执行指定的动作、景别、机位和构图。只有参考图时，围绕同一角色安排九个有区别的动作、表情与机位。保持人物身份、道具、场景与视觉风格连续。口白、镜头说明与时长只作为作画依据，画格内无文字、编号、水印。',
  },
  {
    id: 'builtin_md_3', category: 'storyboard', name: '剧情推演四宫格', summary: '用四个关键时刻表现短事件',
    prompt: '用一张 2×2 四宫格呈现同一事件。左上交代起始状态，右上出现触发，左下表现动作或局面变化，右下呈现结果。四格应有清晰时间顺序，主体造型、空间关系和光线连贯；每格保留一个视觉重点，无文字、编号、水印。',
  },
  {
    id: 'builtin_md_6', category: 'storyboard', name: '25 宫格连贯分镜', summary: '表现较长情节及相邻镜头的衔接',
    prompt: '生成一张 5×5 的连续分镜网格，按行阅读，以 25 个镜头描绘剧情的开场、推进、转折与收束。每格展示明确的动作阶段、视线或环境变化，相邻格避免主体突然换位，维持同一人物、道具和场景关系。适当交替远景、中景和特写，分格完整，无编号、字幕、水印。',
  },
  {
    id: 'frame-minus-5s-default', category: 'storyboard', name: '画面推演 - 5 秒前', summary: '从参考帧推演动作的起因',
    prompt: '以参考图为已发生的时刻，推演同机位、同景别下约 5 秒前的一个画面。依据当前姿态、物体位置和场景线索，表现最合理的准备阶段。保留主体身份、服装、环境、镜头透视和视觉风格；动作与接触关系自然，输出单帧，无新增文字、水印。',
  },
  {
    id: 'frame-plus-3s-default', category: 'storyboard', name: '画面推演 - 3 秒后', summary: '延续参考帧里的动作与环境变化',
    prompt: '以参考图为起点，推演同机位、同景别下约 3 秒后的一个画面。动作延续已有的速度、方向和受力，表情、发丝、衣物及环境细节随动作作合理变化。保留主体身份、服装、场景地标、照明与风格。输出单帧，无新增文字、水印。',
  },
  {
    id: 'character-3view-default', category: 'design', name: '角色三视图', summary: '同一角色的全身正面、侧面、背面',
    prompt: '依据角色参考图或描述，生成横向三格全身转面图。从左到右是正面、左侧面、背面。三格平视、等比例、头顶与脚底对齐，采用自然站姿和中性表情；确保脸型、发型、体型、服装剪裁、配饰和配色一致。背景纯净，光线柔和均匀，全身完整，无附加道具、标签或水印。',
  },
  {
    id: 'character-setting-sheet-default', category: 'design', name: '角色设定图', summary: '面部特写加三张全身视图',
    prompt: '依据角色参考图或描述，生成横版角色设定图。左侧约三分之一为正面头肩特写，右侧等宽并排呈现全身正面、左侧面和背面，自然站姿、脚底对齐。各格统一五官、发型、身材、服装层次、配饰和材质。用浅色背景与柔和均匀的光线清楚展示轮廓，无新增道具、标签或水印。',
  },
  {
    id: 'builtin_md_4', category: 'design', name: '角色脸部三视图', summary: '统一五官的正脸、四分之三和侧脸',
    prompt: '并列展示同一角色的正脸、四分之三侧脸和纯侧脸，三格均为同等大小的头肩肖像。用一致的中性表情、头部高度、焦距和柔光表现相同的骨相、发际线、眼鼻唇比例、肤色与标志性细节。干净背景，无标签、水印。',
  },
  {
    id: 'builtin_md_9', category: 'design', name: '六种基础表情胸像', summary: '用一致机位表现六种情绪',
    aliases: ['6种基础表情胸像'],
    prompt: '以同一个角色制作 2 行 3 列胸像表情参考图，依次呈现平静、微笑、大笑、悲伤、愤怒和惊讶。锁定五官比例、发型、衣着、背景、机位和光线，只改变眉眼、口型与面部肌肉。各格头部大小一致，整体干净，无文字、标签或水印。',
  },
  {
    id: 'builtin_md_8', category: 'design', name: '角色设定参考表', summary: '全身参考、表情和配饰对照',
    prompt: '制作一张角色制作参考表，以角色全身正面为主，旁列同角色的侧背角度、头肩细节、两种典型表情及一组关键配饰。所有视图沿用同一形象、服装和材质；将细节图放在独立区域，轮廓完整，留白清楚。只绘制参考或描述已有的元素，无水印和无关文字。',
  },
  {
    id: 'character-sheet-default', category: 'design', name: '角色服装与道具拆解', summary: '单独展示服装层次、鞋履和随身物件',
    aliases: ['角色板'],
    prompt: '以同一角色的完整全身图为主，在旁边独立展示服装各层、鞋靴、配饰、随身物件和一组表情细节。拆解项遵循参考图或角色描述，不改变剪裁、配色、结构和数量。用浅色背景与清晰留白分隔，避免遮挡与重叠；只有指定的角色资料可以写入画面。',
  },
  {
    id: 'cinematic-character-identity-board-default', category: 'design', name: '电影级角色身份板', summary: '以主形象搭配姿态与肖像研究',
    prompt: '为同一个角色制作 16:9 美术设定板。以一幅偏离中心的全身形象作为主图，周围安排侧背视图、两种代表性姿态、表情肖像及服装细节。所有画面保持统一的身份特征、体型、发型、服装和视觉风格。用不等大的画幅与清晰留白组织版面，画幅互不重叠，无水印或无关文字。',
  },
  {
    id: 'scene-3view-default', category: 'design', name: '场景三视图', summary: '同一空间的正面及左右 45° 视角',
    prompt: '生成同一场景的三幅并列空镜。依次从正面中心线、左前方约 45°、右前方约 45°拍摄，三个机位均面向同一场景核心。保持空间结构、地标、道具相对位置、材质、光源及时间天气一致。透视自然，无镜像、人物、文字、水印。',
  },
  {
    id: 'scene-setting-sheet-default', category: 'design', name: '场景设定图', summary: '四个大全景交代空间布局和反打关系',
    prompt: '依据场景参考图或描述，生成一张 2×2 的横向设定图。四格分别为中心轴正面、左前 45°、右前 45°、从场景核心朝主要入口或来路的反打。各格都是完整空镜，沿用同一空间结构、地标、材质、光线、时间与天候。透视端正，前中后景清楚，无人物、文字、水印。',
  },
  {
    id: 'cinematic-scene-identity-board-default', category: 'design', name: '电影级场景身份板', summary: '用建立镜头搭配机位和材质研究',
    prompt: '制作 16:9 场景美术设定板。用一幅大远景建立镜头展示环境全貌，周围配少量俯视、反打、人眼高度视角及关键材质特写。所有画面描述同一空间，地标、比例、光向、色彩与时代设定统一。画幅大小错落，留白明确，彼此独立且不重叠，无水印或无关文字。',
  },
  {
    id: 'moodboard-default', category: 'design', name: '情绪板', summary: '提炼场景氛围、人物、色彩与质感',
    prompt: '综合剧情和参考素材，制作一张统一美术方向的八区情绪板，包含环境、人物情绪、主题意象、五色调色板、材质特写、运动感、关键道具与抽象氛围图。用主画面确立视觉重点，其余图块配合，色调和光线有明确关联。各区独立留白，无水印及无关文字。',
  },
  {
    id: 'annotation-edit-default', category: 'edit', name: '按标注修改', summary: '按箭头、框选和备注修改指定区域',
    prompt: '以原图为编辑底图，结合标注图的箭头、框选、圈画和备注，逐项修改对应区域。未标注区域保留原有主体身份、构图、背景、画幅、光线和色彩；修改接缝按周边纹理、透视与阴影自然衔接。最终只输出干净成图，去除所有标注线、备注、选框和界面元素。',
  },
  {
    id: 'local-edit-default', category: 'edit', name: '局部修改', summary: '只改描述指定的对象或范围',
    prompt: '以原图为底，只修改描述指定的对象或区域。其余区域保持原有构图、身份、空间位置、材质、光线和色彩。让改动边缘与邻近纹理、透视及光影衔接，保留原始画幅。优先按描述给出的区域和修改内容执行。',
  },
  {
    id: 'clutter-removal-default', category: 'edit', name: '杂物消失', summary: '移除指定杂物并补全被遮挡区域',
    prompt: '移除原图中明确指定的杂物及其投影、反射，依据相邻区域的纹理、透视和照明补全被遮挡的背景。目标之外的主体、构图、颜色和光影保持原样。检查修补边缘，避免重复纹样、涂抹痕迹或新增物件。',
  },
  {
    id: 'canvas-default', category: 'edit', name: '草图转成图', summary: '沿用草图构图、姿势和物体布局',
    aliases: ['画板提示词'],
    prompt: '把参考草图完善为成图。以草图确定画幅、机位、主体比例、姿势和物体位置；按文字要求完善材质、光线与色彩，草图中的说明文字作为绘制指引。保持关键线条表达的轮廓和遮挡关系，成图不显示标注和草稿痕迹。',
  },
  {
    id: 'wardrobe-edit-default', category: 'edit', name: '角色换装', summary: '替换服装并保留人物与原场景',
    prompt: '以第一张参考图作为人物和画面底图，以第二张作为服装参考。替换人物穿着，尽量还原参考服装的剪裁、颜色、材质、图案及细节。保留原人物的脸、发型、身材、姿势、手部和背景，根据身体姿态生成自然褶皱、遮挡和接触阴影。',
  },
  {
    id: 'style-replication-default', category: 'edit', name: '风格复刻', summary: '迁移配色、用光和画面质感',
    prompt: '以第一张图为内容和构图底图，提取风格参考图的用光、色彩、对比度、材质表现与颗粒或笔触。将这些视觉特征应用到底图，保留原主体身份、服装、姿势、场景布局和画幅，不移植参考图的人物、物件、文字或标志。',
  },
  {
    id: 'product-retouch-default', category: 'product', name: '精修产品', summary: '清理污渍和瑕疵，保持产品原貌',
    prompt: '精修参考图中的商品，清除临时污渍、灰尘和不属于产品设计的擦痕。保留产品轮廓、比例、颜色、材质、接口、商标及包装文字；按材质调整高光和阴影，保留真实纹理。干净背景，自然的接触阴影，商品完整清楚。',
  },
  {
    id: 'product-fidelity-default', category: 'product', name: '产品精准还原', summary: '锁定商品结构、标志和包装版式',
    prompt: '以商品参考图为唯一外观依据，保持轮廓、比例、结构、接口、配色、材质、商标位置和包装版式。可按需求改变背景、机位和灯光，保留所有清晰可辨的商品文字与图案；模糊或被遮挡的标识避免猜写或补造。商品完整、清楚且可辨认。',
  },
  {
    id: 'product-composite-default', category: 'product', name: '产品融图', summary: '把参考商品自然置入目标场景',
    prompt: '将第一张图中的产品合入第二张图的场景。锁定产品轮廓、比例、颜色、材质与标识，按场景匹配机位、透视、相对尺度、色温与主光方向。处理前景遮挡、产品触地阴影和材质对应的反射，确保边缘干净，产品融入画面且清晰可辨。',
  },
  {
    id: 'builtin_md_5', category: 'product', name: '产品三视图', summary: '正面、侧面、顶面的正交参考',
    prompt: '把同一件商品以正面、右侧面、顶面并排展示，采用近似正交投影。各视角尺度统一，商品轮廓完整，结构尺寸、颜色、材质、纹理和标识在不同角度对应。统一浅色背景和柔光，无新增尺寸标注或文字。',
  },
  {
    id: 'product-setting-sheet-default', category: 'product', name: '产品设定图', summary: '正、背、左右、顶、底六个标准角度',
    prompt: '将同一商品或道具绘制为 2 行 3 列六视图。按正面、背面、左侧、右侧、顶面、底面顺序排列，采用正交视角，每格居中且比例一致。保持轮廓、结构、接口、反光特征、颜色和标识一致。用浅色背景和均匀柔光展示完整外形，无新增文字、标注和水印。',
  },
  {
    id: 'product-to-lineart-default', category: 'product', name: '产品转线稿', summary: '保留轮廓和结构，输出干净工业线稿',
    prompt: '根据商品参考图绘制黑白工业设计线稿。保留源图机位、比例及产品轮廓，用清晰线条表现部件接缝、接口、曲面和可见结构。主轮廓线略深，内部细节适当减淡；背景留白。隐藏结构、尺寸和功能以已提供资料为准，避免自行推测。',
  },
  {
    id: 'blur-to-hd-default', category: 'quality', name: '糊图变高清', summary: '修复轻度模糊与压缩伪影',
    prompt: '在原画幅内修复可辨认的轻度模糊、边缘抖动和压缩伪影。保留构图、主体身份、轮廓、颜色、原有文字和自然纹理。只恢复有原图依据的边缘与细节，避免过度锐化、重新绘制五官或补造模糊文字。',
  },
  {
    id: 'gpt-denoise-default', category: 'quality', name: '画面降噪去脏', summary: '去除脏噪点，保留皮肤和材质纹理',
    aliases: ['GPT噪点消除'],
    prompt: '清理原图的彩色噪点、脏斑和压缩块，对暗部优先做局部降噪。保留原有构图、人物、场景、文字、光影和风格，区分噪点与真实的毛发、织物、皮肤或有意的胶片颗粒。边缘与渐变保持自然，避免磨皮、塑料质感或强锐化。',
  },
  {
    id: 'upscale-default', category: 'quality', name: '高清放大', summary: '为高分辨率输出保留边缘和细节',
    prompt: '按所选输出分辨率生成参考图的放大结果，保持原画幅、主体比例、构图、原有文字及色彩。恢复原图有依据的边缘与纹理，避免光晕、过锐、锯齿或凭空添加细节。保留自然颗粒和柔焦等原本属于画面风格的特征。',
  },
  {
    id: 'lighting-correction-default', category: 'quality', name: '光影校正', summary: '校正曝光、色温和亮暗过渡',
    prompt: '优化参考图的曝光与白平衡，协调高光、人物肤色、中间调和暗部层次。保留原光源方位、主体、构图与场景结构；让阴影顺着一致的光线方向自然落下。避免高光溢出、暗部压黑或全画面偏色。',
  },
  {
    id: 'tone-reference-default', category: 'quality', name: '影调参考', summary: '只借用参考图的色彩和明暗关系',
    prompt: '以第一张图为底，从影调参考图提取白平衡、整体色彩、反差、饱和度与高光暗部倾向。保留底图的人物、场景、构图、几何结构和原有文字，按画面内容自然映射色彩，不引入参考图的任何具体元素。',
  },
  {
    id: 'skin-texture-default', category: 'quality', name: '真实肤质', summary: '保留面部身份和自然皮肤细节',
    prompt: '保留人物五官比例、表情和原有光向，恢复符合拍摄距离的毛孔、细纹、轻微肤色差与柔和高光。皮肤质感自然，眼周和发际线过渡真实，避免磨皮蜡感、大片油光、过度对称或夸张锐化。',
  },
  {
    id: 'builtin_md_1', category: 'camera', name: '多机位九宫格', summary: '围绕同一主体切换九个机位',
    prompt: '输出单张 3×3 多机位参考图，依次展示正面、左前、左侧、低角度、平视中景、高角度、背面、右后和垂直俯视。九格观察同一主体和场景，主体形态、姿势、光线及时刻一致。机位变化方向清楚，保证每格独立完整，无编号、水印。',
  },
  {
    id: 'builtin_md_2', category: 'camera', name: '多机位九宫格 4K', summary: '九机位参考图，建议配合 4K 输出设置',
    prompt: '在当前输出分辨率下制作 3×3 多机位参考图，依次为正面、左前、左侧、低角度、平视中景、高角度、背面、右后和垂直俯视。各机位保持同一主体、姿势、用光和场景，格线一致，优先让完整轮廓、相对尺度和材质细节清晰可辨，无新增文字、水印。',
  },
  {
    id: 'builtin_md_10', category: 'camera', name: '360° 全景图', summary: '输出适合全景查看的 2:1 等距柱状图',
    aliases: ['360全景图'],
    prompt: '以指定地点为相机中心，生成单张 2:1 等距柱状全景图，水平完整覆盖 360°，垂直覆盖 180°。地平线保持水平，左右边缘的建筑、地面、天空纹理与光线无缝衔接；场景结构符合连续空间。画面无拼贴分格、文字或水印。',
  },
  {
    id: 'builtin_md_7', category: 'camera', name: '六种电影布光对比', summary: '同一构图下对比六种光照方案',
    aliases: ['电影级光影校正'],
    prompt: '以同一主体和场景绘制 2 行 3 列的布光对比图。按顺序呈现夕阳暖逆光、阴天漫射光、夜景霓虹光、正午直射光、伦勃朗侧光和低调明暗对比。六格使用同一机位、焦距、构图、主体姿势及场景元素，仅改变布光与相应的色温、反射、阴影和曝光。无新增文字、水印。',
  },
];

const videoPresets: CanvasPromptPreset[] = [
  {
    id: 'video-push-in', category: 'camera', name: '镜头缓慢推进', summary: '从原有景别推向主体并保持构图连续',
    prompt: '镜头沿当前视轴平稳缓慢推进，从起始景别逐步收紧到主体近景。主体保持原有方位、身份和外观，前景与背景随镜头运动出现自然视差。推至目标构图后短暂停留，动作和光线保持连贯。',
  },
  {
    id: 'video-physical-motion', category: 'motion', name: '真实物理运动', summary: '强调重量、惯性、接触和材质反馈',
    prompt: '动作遵循重力、惯性和真实受力。主体先蓄力再加速，减速和停顿有自然过渡；脚底踩实，手与物接触时有正确的遮挡和受力。发丝、衣摆和软性材质随运动与环境产生延迟反馈，避免滑步、穿模、反重力或突然变形。',
  },
  {
    id: 'video-depth-reference', category: 'motion', name: '深度视频参考', summary: '沿用参考视频的空间、运动节奏和运镜',
    prompt: '用指定的参考视频作为深度与运动依据，沿用主体位置、远近层次、遮挡关系、动作节奏、构图与机位运动。根据指定的角色、服装、道具与场景素材重建外观，保持参考运动与目标主体一一对应。环境接触、尺度和前后关系随时间一致。',
  },
  {
    id: 'video-character-consistency', category: 'motion', name: '多角色一致性', summary: '稳定各人物的身份、服装和动作归属',
    prompt: '每个角色沿用各自绑定的参考特征，固定面部、发型、体型、衣着和配饰。跨镜头保持角色站位、运动方向和动作归属清楚。交叠、转身、离开或重新入画时保留原身份；人物之间避免互换外观、融合肢体或复制。',
  },
  {
    id: 'video-instrumental', category: 'audio', name: '背景配乐 · 纯音乐', summary: '按画面节奏安排无演唱的配乐',
    prompt: '使用纯器乐作背景配乐，无演唱、歌词或人声采样。旋律和节拍配合画面的起承转合，转场与关键动作可用克制的音乐重音。控制背景音乐音量，给已有对白和关键音效留出空间，结尾自然收束。',
  },
];

export function canvasPromptPresets(isVideo: boolean): readonly CanvasPromptPreset[] {
  return isVideo ? videoPresets : imagePresets;
}
