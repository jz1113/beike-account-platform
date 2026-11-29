import { compilerSettings } from "./studioConnections";
import type { StudioScene } from '@client/features/canvas/model/types';

function usesStoryboardSheets(node:StudioScene['nodes'][number]) {
  const settings=compilerSettings(node);
  return settings.beikeWardrobeStage!=='video' && settings.beikeWardrobeStage!=='reference' && !settings.beikeArchivedOpeningReference;
}

/** Repair visible wiring only inside the source video's custom recreation workflow. */
export function wireStudioStoryboards(scene:StudioScene):StudioScene {
 const byId=new Map(scene.nodes.map(node=>[node.id,node]));
 const connections=scene.connections.filter(edge=>{
  const from=byId.get(edge.from),target=byId.get(edge.to);
  if(!from||!target)return true;
  const sheet=compilerSettings(from),owner=compilerSettings(target);
  const compiler=byId.get(String(owner.beikeCompilerSource||''));
  const source=owner.beikeStoryboardSceneSourceId||(compiler&&compilerSettings(compiler).beikeStoryboardSceneSourceId);
  return !sheet.beikeStoryboardSourceId||usesStoryboardSheets(target)&&
    (!source||sheet.beikeStoryboardSourceId===source&&sheet.beikeStoryboardActive!==false&&sheet.beikeStoryboardFacesMasked===true);
 });
 const before=connections.length;
 for(const sheet of scene.nodes) {
  const s=compilerSettings(sheet),source=s.beikeStoryboardSourceId;
  if(typeof source!=='string'||s.beikeStoryboardFacesMasked!==true||s.beikeStoryboardActive===false)continue;
  const reachable=new Set([source]),pending=[source];
  while(pending.length){const id=pending.shift()!;for(const edge of scene.connections.filter(e=>e.from===id)) {
   if(!reachable.has(edge.to)){reachable.add(edge.to);pending.push(edge.to);}
  }}
  const targets=scene.nodes.filter(n=>reachable.has(n.id)&&
    (compilerSettings(n).beikePromptCompiler===true||compilerSettings(n).beikeInlineVideoPrompt===true));
  if(!targets.length)continue;
  const compilerIds=new Set(targets.map(n=>n.id));
  const ids=new Set([...compilerIds,...scene.nodes.filter(n=>reachable.has(n.id)&&(compilerSettings(n).beikeStoryboardSceneSourceId===source||n.id.endsWith('-analysis')||compilerSettings(n).beikeTextResultRequired===true)||compilerIds.has(String(compilerSettings(n).beikeCompilerSource))).map(n=>n.id)]);
  const eligible=Array.from(ids).filter(id=>usesStoryboardSheets(byId.get(id)!));
  for(const [from,to] of [[source,sheet.id],...eligible.map(id=>[sheet.id,id])])if(from!==to&&!connections.some(e=>e.from===from&&e.to===to))connections.push({id:`${from}-storyboard-${to}`,from,to});
 }
 return connections.length===before&&before===scene.connections.length?scene:{...scene,connections};
}
