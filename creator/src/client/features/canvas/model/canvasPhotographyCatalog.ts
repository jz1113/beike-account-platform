import animation2dCover from '@client/assets/photography/style-animation-2d.webp';
import animation3dCover from '@client/assets/photography/style-animation-3d.webp';
import artNouveauCover from '@client/assets/photography/style-art-nouveau.webp';
import bauhausCover from '@client/assets/photography/style-bauhaus.webp';
import clayCover from '@client/assets/photography/style-clay.webp';
import editorialCover from '@client/assets/photography/style-editorial.webp';
import fantasyCover from '@client/assets/photography/style-fantasy.webp';
import filmNoirCover from '@client/assets/photography/style-film-noir.webp';
import folkloreCover from '@client/assets/photography/style-folklore.webp';
import gongbiCover from '@client/assets/photography/style-gongbi.webp';
import hongKongCover from '@client/assets/photography/style-hong-kong.webp';
import impressionismCover from '@client/assets/photography/style-impressionism.webp';
import inkAnimationCover from '@client/assets/photography/style-ink-animation.webp';
import modernChineseCover from '@client/assets/photography/style-modern-chinese.webp';
import nostalgiaCover from '@client/assets/photography/style-nostalgia.webp';
import paperCutCover from '@client/assets/photography/style-paper-cut.webp';
import spyCover from '@client/assets/photography/style-spy.webp';
import ukiyoECover from '@client/assets/photography/style-ukiyo-e.webp';
import urbanCover from '@client/assets/photography/style-urban.webp';
import wastelandCover from '@client/assets/photography/style-wasteland.webp';
import watercolorCover from '@client/assets/photography/style-watercolor.webp';
import wuxiaCover from '@client/assets/photography/style-wuxia.webp';

export const PHOTOGRAPHY_STYLES = [
  { id: 'fantasy', category: 'liveAction', image: fantasyCover, prompt: '东方仙侠电影质感，飘逸衣料、云雾层次、清透冷光与写实布景' },
  { id: 'wuxia', category: 'liveAction', image: wuxiaCover, prompt: '武侠江湖电影质感，实景山野、硬朗剪影、风沙和大面积明暗对比' },
  { id: 'modernChinese', category: 'liveAction', image: modernChineseCover, prompt: '新中式美学，结合现代造型与克制的东方留白，讲究材质、线条和自然漫射光' },
  { id: 'spy', category: 'liveAction', image: spyCover, prompt: '民国谍战片质感，年代布景，低调照明、深阴影与细微胶片颗粒' },
  { id: 'hongKong', category: 'liveAction', image: hongKongCover, prompt: '港风复古电影质感，钨丝与霓虹混合光，暗部偏青，暖调肤色与粗细自然的胶片颗粒' },
  { id: 'nostalgia', category: 'liveAction', image: nostalgiaCover, prompt: '年代怀旧纪实质感，自然光、温和褪色和轻微胶片颗粒，保留生活细节' },
  { id: 'urban', category: 'liveAction', image: urbanCover, prompt: '都市职场电影质感，利落线条、玻璃与金属空间、清晰层次和冷静光线' },
  { id: 'folklore', category: 'liveAction', image: folkloreCover, prompt: '中式民俗悬疑，幽暗环境与局部灯火，雾气、影子和低饱和自然材质' },
  { id: 'editorial', category: 'liveAction', image: editorialCover, prompt: '高质感时尚电影，精细材质和肤色，柔和明暗过渡，控制高光与背景细节' },
  { id: 'wasteland', category: 'liveAction', image: wastelandCover, prompt: '末日废土电影质感，灰尘与腐蚀材质，低饱和环境和稀薄散射光' },
  { id: 'animation3d', category: 'animation', image: animation3dCover, prompt: '3D 国风动画，风格化人物比例，雕塑感体积、细致材质和戏剧性轮廓光' },
  { id: 'animation2d', category: 'animation', image: animation2dCover, prompt: '2D 国风动画，清晰线稿、手绘背景、赛璐璐明暗分区和有意控制的颜色层次' },
  { id: 'ink', category: 'animation', image: inkAnimationCover, prompt: '国风水墨动画，宣纸肌理、浓淡墨线、泼墨层次和大片留白' },
  { id: 'clay', category: 'animation', image: clayCover, prompt: '黏土定格动画，保留手工捏塑纹理，微缩布景、柔和布光和真实接触阴影' },
  { id: 'ukiyoE', category: 'artDesign', image: ukiyoECover, prompt: '浮世绘木刻，清晰的雕版轮廓、平面套色、局部色阶过渡和细微的和纸印刷纹理，用色块组织层次' },
  { id: 'gongbi', category: 'artDesign', image: gongbiCover, prompt: '工笔设色，细劲勾线、层层罩染、清透的绢纸底色与疏密有致的细节，保留主体轮廓与关键结构' },
  { id: 'impressionism', category: 'artDesign', image: impressionismCover, prompt: '印象派油画，短而可见的断续笔触，用相邻色点表现自然光和空气感，物体边缘柔和，细节保留主要特征' },
  { id: 'watercolor', category: 'artDesign', image: watercolorCover, prompt: '水彩绘本，透明叠色、湿画法边缘、自然颜料颗粒和纸面留白，用简洁形体表现原有主体' },
  { id: 'paperCut', category: 'animation', image: paperCutCover, prompt: '纸雕定格，分层剪裁的纸片轮廓、可见纸纤维与切边、层间投影、平面关节拼接与微缩布景质感' },
  { id: 'bauhaus', category: 'artDesign', image: bauhausCover, prompt: '包豪斯海报，清晰的几何块面、网格对齐、有限色彩和明确留白，保留主体识别特征，按用户指定内容呈现文字' },
  { id: 'artNouveau', category: 'artDesign', image: artNouveauCover, prompt: '新艺术装饰插画，以连续的有机曲线、细线勾边、平涂和有节奏的装饰纹样表现画面，装饰让位于原有主体' },
  { id: 'filmNoir', category: 'liveAction', image: filmNoirCover, prompt: '黑色电影质感，低调照明、硬边投影、明暗强反差、深灰暗部与细微胶片颗粒，按照原提示词和配色处理颜色' },
] as const;

export const PHOTOGRAPHY_PALETTES = [
  { id: 'darkGreen', tile: 7, colors: ['#275321', '#0C160C', '#182A13', '#468444', '#83CF8A'] },
  { id: 'coolBlue', tile: 9, colors: ['#183746', '#080E13', '#11242E', '#225166', '#5A899A'] },
  { id: 'moonlight', tile: 0, colors: ['#123E82', '#08152E', '#102852', '#2261AD', '#82B6DF'] },
  { id: 'warmGold', tile: 1, colors: ['#BB8647', '#303827', '#6A552E', '#D4A15C', '#F3CA86'] },
  { id: 'desert', tile: 1, colors: ['#B9461D', '#43170F', '#7E2E17', '#DC671E', '#F8A34D'] },
  { id: 'darkRed', tile: 3, colors: ['#71180E', '#160E0C', '#331411', '#9B2921', '#DF5140'] },
  { id: 'mauve', tile: 2, colors: ['#765E7C', '#25243A', '#4A425B', '#A47793', '#DDB6BE'] },
  { id: 'sand', tile: 2, colors: ['#B69982', '#504238', '#866B5A', '#D4B9A2', '#F4DDC1'] },
  { id: 'monochrome', tile: 3, colors: ['#181818', '#050505', '#444444', '#858585', '#DFDFDF'] },
  { id: 'redGold', tile: 8, colors: ['#AB2D25', '#241615', '#64211C', '#D45631', '#F3AB5C'] },
  { id: 'retro', tile: 5, colors: ['#7A4129', '#19251E', '#3C5135', '#AC6748', '#DDAB6C'] },
  { id: 'neon', tile: 4, colors: ['#286664', '#161E20', '#324442', '#3B9E9C', '#D8AA70'] },
  { id: 'macaron', tile: 5, colors: ['#CC8373', '#556852', '#91A391', '#E3B18E', '#F1D7B1'] },
  { id: 'redBlue', tile: 4, colors: ['#184E7A', '#161320', '#6C1524', '#BE243C', '#43ACD3'] },
  { id: 'violetGold', tile: 0, colors: ['#432983', '#121432', '#28215D', '#7152AB', '#FAC64E'] },
  { id: 'candy', tile: 10, colors: ['#E9B8CA', '#8F89A8', '#B6CEDB', '#F2D1DA', '#F7EBE2'] },
  { id: 'orangeTeal', tile: 7, colors: ['#A74825', '#322421', '#5F3324', '#659281', '#B6E4D1'] },
  { id: 'midnight', tile: 9, colors: ['#254958', '#0B1720', '#152F3D', '#478092', '#9EC1C6'] },
] as const;

export const PHOTOGRAPHY_COMPOSITIONS = [
  { id: 'thirds', tile: 1, prompt: '三分法构图，将主体的视觉重心置于三分线交点，利用留白平衡画面', guide: 'M53 0V90 M107 0V90 M0 30H160 M0 60H160' },
  { id: 'symmetry', tile: 6, prompt: '中心对称构图，主体置于中轴，两侧视觉重量对称并强调纵深', guide: 'M80 0V90' },
  { id: 'diagonal', tile: 4, prompt: '对角线构图，以主体、动作或环境线条形成贯穿画面的斜向视线', guide: 'M0 90L160 0' },
  { id: 'cross', tile: 6, prompt: '十字构图，以水平与垂直轴线的交点建立视觉中心，引导视线交汇', guide: 'M80 0V90 M0 45H160' },
  { id: 'lShape', tile: 3, prompt: 'L 形构图，以侧边垂直元素和底部水平元素形成支撑，保留开阔负空间', guide: 'M36 0V67H160' },
  { id: 'sCurve', tile: 2, prompt: 'S 形构图，用连续的曲线串联近、中、远景，让视线顺着曲线进入画面', guide: 'M150 84C35 76 12 56 83 44S151 14 31 9' },
  { id: 'circle', tile: 7, prompt: '圆形构图，让光线或环境元素围合成圆形，视线聚焦圆内主体', guide: 'M80 9A51 36 0 1 1 79.9 9Z' },
  { id: 'triangle', tile: 8, prompt: '金字塔构图，主体形成稳定三角形，上方设视觉焦点、下方安排支撑元素', guide: 'M19 80L80 13L141 80Z' },
  { id: 'radial', tile: 9, prompt: '放射线构图，让透视线、道路或光线向主体所在的消失点收束', guide: 'M0 0L80 47L160 0 M0 45L80 47L160 45 M0 90L80 47L160 90 M80 0V90' },
  { id: 'spiral', tile: 10, prompt: '黄金螺旋构图，以弧形动线将视线逐步引向位于螺旋内端的主体', guide: 'M158 89C158 38 120 6 75 6C35 6 12 31 12 57C12 79 34 87 53 87C74 87 86 74 86 61C86 49 77 43 66 43C56 43 49 50 49 57C49 63 55 68 61 68C67 68 70 64 70 60' },
  { id: 'frame', tile: 3, prompt: '框中框构图，用门窗或前景结构围合主体，留出可见的前景与中景层次', guide: 'M30 16H130Q139 16 139 25V65Q139 74 130 74H30Q21 74 21 65V25Q21 16 30 16Z' },
  { id: 'horizon', tile: 1, prompt: '水平线构图，保持地平线稳定并利用横向延伸元素组织画面层次', guide: 'M0 52H160' },
] as const;
