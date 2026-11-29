import { directorObjText, type DirectorObject3D } from '../model/director3d';

export function exportDirectorObj(objects: DirectorObject3D[]) {
  const url = URL.createObjectURL(new Blob([directorObjText(objects)], { type: 'text/plain' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = 'scene.obj';
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
