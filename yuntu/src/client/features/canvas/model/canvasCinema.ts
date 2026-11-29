import type { CanvasCinemaConfig } from './types';

export interface CinemaDeviceOption {
  id: string;
  name: string;
  image: string;
  prompt: string;
  category?: string;
}

type CameraGrade = { contrast: number; saturation: number; brightness: number; warmth: number; hue: number; grain: number };
type LensLook = { contrast: number; warmth: number; edgeBlur: number; vignette: number; flare?: string };

export const CAMERA_BODIES: Array<CinemaDeviceOption & { look: CameraGrade }> = [
  { id: 'arri-alexa-35', name: '阿莱 Alexa 35', image: '/cinema/arri-alexa-35-hW6-4chH.webp', prompt: 'shot on Arri Alexa 35, balanced warm midtones and gently rolled highlights', look: { contrast: 1.03, saturation: 1.07, brightness: 1.02, warmth: .12, hue: -3, grain: 0 } },
  { id: 'arricam-lt', name: 'Arricam LT', image: '/cinema/arricam-lt-DEzXr_FR.webp', prompt: 'shot on Arricam LT, 35mm cinema film texture, warm muted midtones and textured shadows', look: { contrast: 1.14, saturation: .82, brightness: .95, warmth: .32, hue: -8, grain: .23 } },
  { id: 'arriflex-435', name: '阿莱 435', image: '/cinema/arriflex-435-DqI5jc3N.webp', prompt: 'shot on Arriflex 435, sharp film grain, punchy contrast and muted color', look: { contrast: 1.22, saturation: .88, brightness: .97, warmth: .18, hue: -9, grain: .28 } },
  { id: 'imax-keighley', name: 'IMAX Keighley', image: '/cinema/imax-keighley-Cu9FJnlP.webp', prompt: 'shot on IMAX Keighley camera, large-format clarity, clear separation and open highlights', look: { contrast: 1.07, saturation: 1.13, brightness: 1.04, warmth: .04, hue: -5, grain: .05 } },
  { id: 'panavision-dxl2', name: '潘那维申 DXL2', image: '/cinema/panavision-dxl2-nu2CVKjg .webp', prompt: 'shot on Panavision Millennium DXL2, large-format depth, cool shadow separation and measured contrast', look: { contrast: 1.13, saturation: 1.05, brightness: .96, warmth: .11, hue: 7, grain: 0 } },
  { id: 'red-v-raptor', name: 'RED 猛禽', image: '/cinema/red-v-raptor-DOT1sij6.webp', prompt: 'shot on Red V-Raptor, crisp local contrast and rich clean colors', look: { contrast: 1.19, saturation: 1.2, brightness: 1.02, warmth: 0, hue: 4, grain: 0 } },
  { id: 'sony-venice', name: '索尼 威尼斯', image: '/cinema/sony-venice-BgicSddP.webp', prompt: 'shot on Sony Venice, soft contrast, neutral warmth and open shadows', look: { contrast: .94, saturation: .91, brightness: 1.04, warmth: .09, hue: 6, grain: 0 } },
  { id: 'imax-film', name: 'IMAX 胶片机', image: '/cinema/IMAX Film Camera.webp', prompt: 'shot on 70mm IMAX film camera, large-format depth, warm film highlights and fine grain', look: { contrast: 1.14, saturation: .94, brightness: 1.03, warmth: .19, hue: -4, grain: .15 } },
  { id: 'arriflex-16sr', name: '阿莱 16SR', image: '/cinema/Arriflex 16SR.webp', prompt: 'shot on 16mm Arriflex 16SR, 16mm film look, faded warm colors and visible organic grain', look: { contrast: 1.12, saturation: .69, brightness: .91, warmth: .43, hue: -12, grain: .38 } },
  { id: 'arri-alexa-65', name: '阿莱 Alexa 65', image: '/cinema/Alexa 65.webp', prompt: 'shot on Arri Alexa 65, clean luminous midtones and soft highlight transitions', look: { contrast: 1.03, saturation: 1.01, brightness: 1.09, warmth: .05, hue: 0, grain: 0 } },
];

export const CAMERA_LENSES: Array<CinemaDeviceOption & { look: LensLook }> = [
  { id: 'lensbaby', name: 'Lensbaby', image: '/cinema/Lensbaby.webp', prompt: 'Lensbaby lens, selective focus, dreamy blur, creative tilt-shift', look: { contrast: .96, warmth: .04, edgeBlur: 5, vignette: .32 } },
  { id: 'hawk-v-lite', name: 'Hawk V-Lite', image: '/cinema/Hawk V-Lite.webp', prompt: 'Hawk V-Lite anamorphic lens, blue streak flares, oval bokeh, cinematic widescreen', look: { contrast: .99, warmth: 0, edgeBlur: .7, vignette: .13, flare: '#8bb7ff' } },
  { id: 'hawk-class-x', name: 'Hawk Class X', image: '/cinema/hawk-class-x-CD3GvtF4.webp', prompt: 'Hawk Class X anamorphic lens, vintage anamorphic character, soft flares', look: { contrast: .93, warmth: .07, edgeBlur: 1.1, vignette: .18, flare: '#e8bd99' } },
  { id: 'laowa-macro', name: '老蛙 微距', image: '/cinema/Laowa Macro.webp', prompt: 'Laowa Macro lens, extreme close-up detail, razor-sharp focus', look: { contrast: 1.13, warmth: 0, edgeBlur: 1.7, vignette: .16 } },
  { id: 'canon-k35', name: '佳能 K-35', image: '/cinema/canon-k35-BhokCUBz.webp', prompt: 'vintage Canon K-35 lens, soft flares, 70s cinematic glow, warm highlights', look: { contrast: .92, warmth: .22, edgeBlur: 1.9, vignette: .18, flare: '#dfae8a' } },
  { id: 'jdc-xtal', name: 'JDC 变形镜头', image: '/cinema/JDC Xtal Xpress.webp', prompt: 'JDC Xtal Xpress anamorphic, vintage anamorphic texture, artistic flares', look: { contrast: .95, warmth: .05, edgeBlur: 1.2, vignette: .21, flare: '#b8b6ef' } },
  { id: 'arri-signature', name: '阿莱 签名定焦', image: '/cinema/arri-signature-prime-ZwjUyRcz.webp', prompt: 'ARRI Signature Prime lens, natural bokeh, creamy fall-off, cinema-grade clarity', look: { contrast: 1.01, warmth: .04, edgeBlur: .9, vignette: .05 } },
  { id: 'cooke-s4', name: '库克 S4', image: '/cinema/cooke-s4-BKM_5Nte.webp', prompt: 'Cooke S4 prime lens, warm skin tones, smooth organic texture', look: { contrast: .97, warmth: .17, edgeBlur: 1.1, vignette: .09 } },
  { id: 'cooke-sf-18x', name: '库克 SF 18x', image: '/cinema/cooke-sf-18x-BegGlnlc.webp', prompt: 'Cooke SF 18x zoom lens, cinematic zoom character, smooth focus breathing', look: { contrast: .98, warmth: .08, edgeBlur: .7, vignette: .11 } },
  { id: 'cooke-speed-panchro', name: '库克 Speed Panchro', image: '/cinema/cooke-speed-panchro-jWogQ6i5.webp', prompt: 'Cooke Speed Panchro vintage lens, classic Hollywood look, soft bokeh', look: { contrast: .9, warmth: .25, edgeBlur: 1.6, vignette: .24 } },
  { id: 'petzval', name: '佩兹瓦尔', image: '/cinema/Petzval.webp', prompt: 'Petzval lens, swirly bokeh, sharp center focus', look: { contrast: 1.03, warmth: .08, edgeBlur: 4.5, vignette: .29 } },
  { id: 'helios', name: '八羽怪', image: '/cinema/helios-CWg35ubk.webp', prompt: 'Helios 44-2 lens, distinctive swirly bokeh, vintage character', look: { contrast: .98, warmth: .13, edgeBlur: 3.7, vignette: .25 } },
  { id: 'zeiss-ultra', name: '蔡司 Ultra Prime', image: '/cinema/zeiss-ultra-prime-DdBHzrBr.webp', prompt: 'Zeiss Ultra Prime lens, high contrast, clinical sharpness', look: { contrast: 1.16, warmth: 0, edgeBlur: 0, vignette: .03 } },
  { id: 'panavision-c', name: '潘那维申 C系列', image: '/cinema/panavision-c-series-LLl1Xpct.webp', prompt: 'Panavision C-Series anamorphic, classic blue flares', look: { contrast: .97, warmth: .06, edgeBlur: 1.1, vignette: .15, flare: '#88bbff' } },
  { id: 'panavision-primo', name: '潘那维申 Primo', image: '/cinema/panavision-primo-Cui4J6lP.webp', prompt: 'Panavision Primo lens, high color saturation, iconic sharpness', look: { contrast: 1.12, warmth: .025, edgeBlur: 0, vignette: .07 } },
];

export const CAMERA_FOCAL_LENGTHS: Array<CinemaDeviceOption & { previewScale: number }> = [
  { id: '8', name: '8mm', category: '超广角', image: '', prompt: '8mm focal length, ultra-wide angle, expansive perspective', previewScale: 1 },
  { id: '14', name: '14mm', category: '超广角', image: '', prompt: '14mm focal length, ultra-wide angle, expansive perspective', previewScale: 1.035 },
  { id: '24', name: '24mm', category: '叙事广角', image: '', prompt: '24mm focal length, wide angle, storytelling environment', previewScale: 1.085 },
  { id: '35', name: '35mm', category: '叙事广角', image: '', prompt: '35mm focal length, wide angle, storytelling environment', previewScale: 1.16 },
  { id: '50', name: '50mm', category: '标准镜头', image: '', prompt: '50mm focal length, standard lens, human eye perspective', previewScale: 1.31 },
  { id: '85', name: '85mm', category: '肖像长焦', image: '', prompt: '85mm focal length, telephoto, shallow depth of field, creamy bokeh', previewScale: 1.56 },
  { id: '135', name: '135mm', category: '肖像长焦', image: '', prompt: '135mm focal length, telephoto, shallow depth of field, creamy bokeh', previewScale: 1.85 },
];

export const CAMERA_APERTURES: Array<CinemaDeviceOption & { previewBlur: number }> = [
  { id: 'f1.4', name: 'f/1.4', image: '/cinema/f1_4-DoQLC9Jc.webp', prompt: 'f/1.4 aperture, extremely shallow depth of field, creamy bokeh, subject isolation, dreamy background blur', previewBlur: 7 },
  { id: 'f4', name: 'f/4', image: '/cinema/f4-Or-YmP2I.webp', prompt: 'f/4 aperture, balanced depth of field, moderate bokeh, natural subject separation', previewBlur: 3 },
  { id: 'f11', name: 'f/11', image: '/cinema/f-11.webp', prompt: 'f/11 aperture, deep depth of field, sharp foreground and background, landscape clarity', previewBlur: 0 },
];

export function hasActiveCinemaConfig(config?: CanvasCinemaConfig | null): boolean {
  if (!config) return false;
  return Boolean(config.cameraId || config.lensId || config.focalLengthId || config.apertureId);
}

export function resolveCinemaSelection(config?: CanvasCinemaConfig | null) {
  return {
    body: CAMERA_BODIES.find(item => item.id === config?.cameraId),
    lens: CAMERA_LENSES.find(item => item.id === config?.lensId),
    focal: CAMERA_FOCAL_LENGTHS.find(item => item.id === config?.focalLengthId),
    aperture: CAMERA_APERTURES.find(item => item.id === config?.apertureId),
  };
}

export function buildCinemaPrompt(config?: CanvasCinemaConfig | null): string {
  const { body, lens, focal, aperture } = resolveCinemaSelection(config);
  return [body?.prompt, lens?.prompt, focal?.prompt, aperture?.prompt].filter(Boolean).join(', ');
}
