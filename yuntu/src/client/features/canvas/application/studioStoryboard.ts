import { fetchMediaBlob } from '@client/shared/media/downloadMedia';
import { extractVideoFrame } from './canvasVideoFrame';
import { compilerSettings } from "../model/studioConnections";
import { studioNodeMedia } from "../model/studioConnections";
import type { StudioScene } from "../model/types";

/** More detail for short fast-cut clips, bounded to 60 frames for local extraction. */
export function storyboardSampleTimes(duration:number):number[] {
 if(!Number.isFinite(duration)||duration<=0||duration>60)throw new Error('免费分镜图支持60秒以内视频，请先选取片段');
 const interval=duration<=30?.5:1;
 return Array.from({length:Math.ceil(duration/interval)},(_,index)=>index*interval);
}

export function storyboardTimecode(time:number):string {
 const milliseconds=Math.round(time*1000);
 return `00:${String(Math.floor(milliseconds/60000)).padStart(2,'0')}:${String(Math.floor(milliseconds/1000)%60).padStart(2,'0')}.${String(milliseconds%1000).padStart(3,'0')}`;
}

export interface StudioStoryboardFrame {time:number;dataUrl:string}

export async function extractStudioStoryboard(url:string,onProgress:(current:number,total:number)=>void,signal:AbortSignal) {
 signal.throwIfAborted();
 const first=await extractVideoFrame(url,0);
 const times=storyboardSampleTimes(first.duration),total=times.length,frames:StudioStoryboardFrame[]=[];
 for(let index=0;index<total;index++) {
  signal.throwIfAborted();
  const second=times[index],frame=index===0?first:await extractVideoFrame(url,second);
  frames.push({time:second,dataUrl:await maskStoryboardFaces(frame.dataUrl,signal)});onProgress(index+1,total);
 }
 return frames;
}

export async function studioStoryboardSheet(frames:StudioStoryboardFrame[]) {
 if(!frames.length)throw new Error('没有可用分镜帧');
 const images=await Promise.all(frames.map(frame=>new Promise<HTMLImageElement>((resolve,reject)=>{const image=new Image();image.onload=()=>resolve(image);image.onerror=()=>reject(new Error('分镜帧读取失败'));image.src=frame.dataUrl;})));
 const width=240,height=320,columns=4,gap=5;
 const canvas=document.createElement('canvas');canvas.width=columns*(width+gap)+gap;canvas.height=Math.ceil(frames.length/columns)*(height+gap)+gap;
 const context=canvas.getContext('2d');if(!context)throw new Error('无法绘制分镜图');
 context.fillStyle='#171719';context.fillRect(0,0,canvas.width,canvas.height);
 images.forEach((image,index)=>{
  const x=gap+index%columns*(width+gap),y=gap+Math.floor(index/columns)*(height+gap),scale=Math.min(width/image.width,height/image.height);
  const w=image.width*scale,h=image.height*scale;
  context.drawImage(image,x+(width-w)/2,y+(height-h)/2,w,h);
  context.fillStyle='#0009';context.fillRect(x,y,128,23);context.fillStyle='white';context.font='15px monospace';
  context.fillText(storyboardTimecode(frames[index].time),x+3,y+17);
 });
 return canvas.toDataURL('image/jpeg',0.9);
}

/** Only a processed copy leaves the extractor; detector errors abort instead of sending the original. */
async function maskStoryboardFaces(dataUrl:string,signal:AbortSignal) {
 const image=new Image();image.src=dataUrl;await image.decode();signal.throwIfAborted();
 const {detectImageFaces}=await import('@client/shared/media/faceDetector');
 const regions=await detectImageFaces(image);signal.throwIfAborted();
 const canvas=document.createElement('canvas');canvas.width=image.naturalWidth;canvas.height=image.naturalHeight;
 const context=canvas.getContext('2d');if(!context)throw new Error('无法生成人脸打码副本');
 context.drawImage(image,0,0);context.fillStyle='#252525';
 for(const face of regions) {
  context.beginPath();
  context.ellipse((face.x+face.width/2)*canvas.width,(face.y+face.height/2)*canvas.height,face.width*canvas.width/2,face.height*canvas.height/2,0,0,Math.PI*2);
  context.fill();
 }
 return canvas.toDataURL('image/jpeg',.92);
}

export function isStudioPersonCardSlot(scene: StudioScene | undefined, nodeId: string): boolean {
 if (!nodeId.endsWith('-person')) return false;
 const sourceId = nodeId.replace(/-person$/, '-source');
 const videoId = nodeId.replace(/-person$/, '-video');
 return scene?.nodes.some(node => {
  const settings = compilerSettings(node);
  return settings.beikeStoryboardSceneSourceId === sourceId ||
   (node.id === videoId && (settings.beikeVideoWorkflow === 'depth-copy' || settings.beikeVideoWorkflow === 'w3-copy'));
 }) ?? false;
}

const personCardMasks = [
 { x: 0.103, y: 0.113, width: 0.061, height: 0.105 },
 { x: 0.328, y: 0.127, width: 0.042, height: 0.087 },
];

export function paintStudioPersonCardMasks(ctx: CanvasRenderingContext2D) {
 const { width, height } = ctx.canvas;
 ctx.fillStyle = '#252525';
 for (const region of personCardMasks) {
  ctx.fillRect(region.x * width, region.y * height, region.width * width, region.height * height);
 }
}

/** Recognize the white 16:9 portrait card before applying its two small face masks. */
export async function maskStudioPersonCard(url: string, signal: AbortSignal): Promise<Blob | undefined> {
 const source = URL.createObjectURL(await fetchMediaBlob(url));
 try {
  const image = new Image();
  image.src = source;
  await image.decode();
  signal.throwIfAborted();
  const { naturalWidth: width, naturalHeight: height } = image;
  if (Math.abs(width / height - 16 / 9) > 0.035) return;
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d');
  if (!ctx) throw new Error('无法创建人物图打码画布');
  ctx.drawImage(image, 0, 0);
  const pixel = (x: number, y: number) => ctx.getImageData(Math.floor(x * width), Math.floor(y * height), 1, 1).data;
  if (personCardMasks.every(r => pixel(r.x + r.width / 2, r.y + r.height / 2).slice(0, 3).every(c => Math.abs(c - 37) < 5))) return;
  const gutters = [0.23, 0.44, 0.65].flatMap(x => [0.25, 0.45, 0.68].map(y => pixel(x, y)));
  if (gutters.filter(rgb => rgb[3] === 255 && rgb.slice(0, 3).every(c => c >= 220)).length < 8) return;

  const { detectImageFaces } = await import('@client/shared/media/faceDetector');
  const hasFace = async (x: number, y: number, w: number, h: number) => {
   const crop = document.createElement('canvas');
   const scale = Math.min(1, 512 / Math.max(w * width, h * height));
   crop.width = Math.round(w * width * scale);
   crop.height = Math.round(h * height * scale);
   const context = crop.getContext('2d');
   if (!context) throw new Error('无法读取人物图局部');
   context.drawImage(image, x * width, y * height, w * width, h * height, 0, 0, crop.width, crop.height);
   const sample = new Image();
   sample.src = crop.toDataURL('image/png');
   await sample.decode();
   signal.throwIfAborted();
   return (await detectImageFaces(sample)).some(face => {
    const centerX = x + (face.x + face.width / 2) * w;
    const centerY = y + (face.y + face.height / 2) * h;
    return x > 0.5 || (centerX >= personCardMasks[0].x && centerX <= personCardMasks[0].x + personCardMasks[0].width &&
      centerY >= personCardMasks[0].y && centerY <= personCardMasks[0].y + personCardMasks[0].height);
   });
  };
  if (!await hasFace(0.06, 0.06, 0.15, 0.22) || !await hasFace(0.69, 0.14, 0.30, 0.51)) return;
  signal.throwIfAborted();
  paintStudioPersonCardMasks(ctx);
  return await new Promise<Blob>((resolve, reject) => {
   canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error('无法导出人物图打码副本')), 'image/png');
  });
 } finally {
  URL.revokeObjectURL(source);
 }
}

/** A normal image node keeps full sheet resolution while occupying a small canvas card. */
export function studioStoryboardNode(source:StudioScene['nodes'][number],url:string,count:number,id:string,page=0,interval=.5):StudioScene['nodes'][number] {
 return {id,type:'input-image',nodeName:`${source.nodeName||'视频'} · 分镜图${page+1}（人脸已处理）`,content:url,x:Number(source.x||0)+Number(source.width||340)+64,y:Number(source.y||0)+page*400,width:300,height:360,
 settings:{mediaType:'image',beikeStoryboardSourceId:source.id,beikeStoryboardFrameCount:count,beikeStoryboardPageIndex:page,beikeStoryboardActive:true,beikeStoryboardInterval:interval,beikeStoryboardFacesMasked:true}};
}

export function storyboardSourceKey(node:StudioScene['nodes'][number]):string {
 const media=studioNodeMedia(node);
 return media.url?(media.assetId?`asset:${media.assetId}`:media.url):'';
}

/** An absent legacy key or a retired sheet is not evidence of a replaced video. */
export function storyboardSourceChanged(pages:StudioScene['nodes'],current:string,previous?:string):boolean {
 if(!current)return false;
 if(previous)return previous!==current;
 const keys=pages.map(compilerSettings).filter(s=>s.beikeStoryboardActive!==false)
  .map(s=>s.beikeStoryboardSourceKey).filter(key=>typeof key==='string'&&key.length>0);
 return keys.length>0&&!keys.includes(current);
}

/** Only custom recreation source nodes auto-extract; other videos retain their manual tool. */
export function pendingStudioStoryboards(scene:StudioScene,seen:Map<string,string>) {
 const result:string[]=[];
 for(const video of scene.nodes.filter(n=>compilerSettings(n).beikeVideoWorkflow==='depth-copy'&&n.id.endsWith('-video'))) {
  const source=scene.nodes.find(n=>n.id===video.id.slice(0,-6)+'-source');
  if(!source)continue;
  const key=storyboardSourceKey(source),previous=seen.get(source.id);
  if(!key||source.missingMedia||source.isGenerating)continue;
  const pages=scene.nodes.filter(n=>compilerSettings(n).beikeStoryboardSourceId===source.id&&compilerSettings(n).beikeStoryboardActive!==false);
  const matches=pages.length&&pages.every(n=>{const value=compilerSettings(n).beikeStoryboardSourceKey;return value===key||!value&&previous===undefined;});
  if(previous!==key&&!matches)result.push(source.id);
  seen.set(source.id,key);
 }
 return result;
}
