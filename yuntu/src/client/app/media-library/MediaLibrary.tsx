import { FolderInput, Plus, Upload, RefreshCw, Search, X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { releaseCanvasPlayer } from '@client/features/canvas/components/stage/releaseCanvasMedia';
import { MediaFilterDropdown, MediaLibraryResults, ScriptDetail, MediaCollectionControls } from './LibraryMediaCard';
import { WorkspaceAssetModal } from './WorkspaceAssetModal';
import './mediaLibrary.css';
import { useMediaLibrary, folderLabel, WORKSPACE_CATEGORIES } from "./useMediaLibrary";
import type { MediaLibraryProps } from "./useMediaLibrary";

export default function MediaLibrary({ title, onClose, onInsert, onDragChange, onUseReference }: MediaLibraryProps) {
  const {
    preview, scripts, setPreview, folder, savedFolders, setFolder,
    setQuery, setNotice, searchInput, t, query, setPersonaAge,
    setVoiceGender, setVoiceAge, setActionDepth, setActionStyle, filterOptions, root,
    personaAgeOptions, personaAge, voiceGenderOptions, voiceGender, voiceAgeOptions, voiceAge, actionDepthOptions,
    actionDepth, actionStyleOptions, actionStyle, term, busy, setCreatorOpen, activeWorkspaceCategory,
    files, importFiles, directory, loading, refresh, folders,
    visible, notice, loadErrors, folderLoadFailed, failedImports, items,
    selectedKind, openPreview, previewRef, setPreviewError, previewError,
    creatorOpen,
  } = useMediaLibrary();
  const previewScript = preview?.kind === 'script' ? scripts.find(record => record.id === preview.record.id) : undefined;
  const extraFolders = folders
    .filter(node => !node.parent && !WORKSPACE_CATEGORIES.some(category => category.id === node.path))
    .map(node => ({ value: node.path, label: folderLabel(t, node.path), count: node.count }));
  const collectionControls = preview && (
    <MediaCollectionControls
      item={preview}
      folder={folder}
      saved={savedFolders}
      onDone={(message, path) => {
        setPreview(null);
        setFolder(path);
        setQuery('');
        setNotice(message);
      }}
    />
  );
  const search = (
    <div className="bml-search">
      <Search size={15}/>
      <input
        ref={searchInput}
        autoFocus={!!onClose}
        aria-label={t('assets.searchMedia')}
        placeholder={t('assets.searchMediaPlaceholder')}
        value={query}
        onChange={e => setQuery(e.target.value)}
        onKeyDown={e => {
          if (e.key === 'Escape' && query && !e.nativeEvent.isComposing) {
            e.preventDefault();
            e.stopPropagation();
            setQuery('');
          }
        }}
      />
      {query && (
        <button
          type="button"
          aria-label={t('common.clearSearch')}
          onClick={() => {
            setQuery('');
            searchInput.current?.focus();
          }}
        >
          <X size={14}/>
        </button>
      )}
    </div>
  );

  function selectRoot(path: string) {
    setFolder(path);
    setPersonaAge('');
    setVoiceGender('');
    setVoiceAge('');
    setActionDepth('');
    setActionStyle('');
  }

  const subFilters = (
    <>
      {filterOptions.length > 0 && (
        <MediaFilterDropdown
          prefix={t(root === '场景' ? 'assets.space' : root === '人物' ? 'assets.gender' : root === '声音' ? 'assets.type' : 'assets.category')}
          value={root === '人物' && folder.startsWith('人物/') ? folder.split('/').slice(0, 2).join('/') : folder}
          resetValue={root}
          options={filterOptions}
          onChange={next => {
            setFolder(next);
            setVoiceGender('');
            setVoiceAge('');
          }}
        />
      )}
      {root === '人物' && personaAgeOptions.length > 0 && (
        <MediaFilterDropdown
          prefix={t('assets.age')}
          value={personaAge}
          options={personaAgeOptions.map(option => ({ ...option, label: folderLabel(t, option.label) }))}
          onChange={setPersonaAge}
        />
      )}
      {folder === '声音/人声' && voiceGenderOptions.length > 0 && (
        <MediaFilterDropdown
          prefix={t('assets.gender')}
          value={voiceGender}
          options={voiceGenderOptions.map(option => ({ ...option, label: folderLabel(t, option.label) }))}
          onChange={setVoiceGender}
        />
      )}
      {folder === '声音/人声' && voiceAgeOptions.length > 0 && (
        <MediaFilterDropdown
          prefix={t('assets.age')}
          value={voiceAge}
          options={voiceAgeOptions.map(option => ({ ...option, label: folderLabel(t, option.label) }))}
          onChange={setVoiceAge}
        />
      )}
      {root === '动作' && actionDepthOptions.some(o => o.count > 0) && (
        <MediaFilterDropdown
          prefix={t('assets.form')}
          value={actionDepth}
          options={actionDepthOptions.map(option => ({ ...option, label: folderLabel(t, option.label) }))}
          onChange={setActionDepth}
        />
      )}
      {root === '动作' && actionStyleOptions.some(o => o.count > 0) && (
        <MediaFilterDropdown
          prefix={t('assets.type')}
          value={actionStyle}
          options={actionStyleOptions.map(option => ({ ...option, label: folderLabel(t, option.label) }))}
          onChange={setActionStyle}
        />
      )}
    </>
  );

  const hasSubFilters = filterOptions.length > 0
    || root === '人物'
    || folder === '声音/人声'
    || (root === '动作' && (actionDepthOptions.some(o => o.count > 0) || actionStyleOptions.some(o => o.count > 0)));

  const workspaceCreateCard = activeWorkspaceCategory && !term ? (
    <article className="bml-create-entry">
      <button
        type="button"
        disabled={busy}
        onClick={() => setCreatorOpen(true)}
        aria-label={t(activeWorkspaceCategory.addKey)}
        className="bml-create-button"
      >
        <Plus size={22} strokeWidth={1.75}/>
      </button>
      <div className="bml-create-caption">
        <span>{t(busy ? 'assets.importing' : activeWorkspaceCategory.addKey)}</span>
      </div>
    </article>
  ) : undefined;

  return (
    <section className="beike-media-library bml-workspace" data-root={root} aria-label={title ?? t('assets.libraryLabel')}>
      {onClose && <>
        <input
          hidden
          ref={files}
          type="file"
          accept="image/*,audio/*"
          multiple
          onChange={e => {
            void importFiles(Array.from(e.target.files ?? []));
            e.target.value = '';
          }}
        />
        <input
          hidden
          ref={el => {
            directory.current = el;
            el?.setAttribute('webkitdirectory', '');
          }}
          type="file"
          multiple
          onChange={e => {
            void importFiles(Array.from(e.target.files ?? []));
            e.target.value = '';
          }}
        />
        <header>
          <h2>{title ?? t('canvas.mediaLibrary')}</h2>
          <div className="bml-tools">
            {root !== '动作' && (
              <>
                <button className="bml-import" disabled={busy} onClick={() => files.current?.click()}>
                  <Upload size={14}/>
                  {t(busy ? 'assets.importing' : 'assets.importFiles')}
                </button>
                <button disabled={busy} onClick={() => directory.current?.click()}>
                  <FolderInput size={14}/>
                  {t('assets.importFolder')}
                </button>
              </>
            )}
            <button
              disabled={loading}
              aria-label={t('assets.refreshLibrary')}
              title={t(loading ? 'assets.loadingMediaHint' : 'assets.refreshLibrary')}
              onClick={refresh}
            >
              <RefreshCw size={16}/>
            </button>
            <button aria-label={t('assets.closeLibrary')} onClick={onClose}>
              <X size={17}/>
            </button>
          </div>
        </header>
      </>}
      <main>
        <div className="bml-category-bar">
          <div className="bml-workspace-nav-row">
            <nav className="bml-workspace-tabs" aria-label={t('assets.classifications')}>
              {WORKSPACE_CATEGORIES.map(category => (
                <button
                  key={category.id}
                  type="button"
                  aria-pressed={root === category.id}
                  onClick={() => selectRoot(category.id)}
                >
                  {t(category.labelKey)}
                </button>
              ))}
            </nav>
            {extraFolders.length > 0 && (
              <MediaFilterDropdown
                prefix={t('assets.folders')}
                value={root}
                resetValue={WORKSPACE_CATEGORIES[0].id}
                options={extraFolders}
                onChange={selectRoot}
              />
            )}
            {hasSubFilters && (
              <>
                <span className="bml-workspace-divider" aria-hidden="true"/>
                <div className="bml-subfilter-group">{subFilters}</div>
              </>
            )}
          </div>
          <div className="bml-workspace-actions">
            {search}
          </div>
        </div>
        {onDragChange && (
          <p className="bml-replace-hint">{t('assets.replaceNodeHint')}</p>
        )}
        {(notice || loadErrors.length > 0 || folderLoadFailed) && (
          <p className="bml-notice" role="status">
            {[notice, folderLoadFailed ? t('assets.production.failedFolders') : '', ...loadErrors.map(key => t(key))].filter(Boolean).join(' ')}
          </p>
        )}
        {!!failedImports.length && (
          <button disabled={busy} onClick={() => void importFiles(failedImports)}>
            {busy ? t('assets.retrying') : t('assets.retryItems', { count: failedImports.length })}
          </button>
        )}
        {!visible.length && !workspaceCreateCard ? (
          <div className="bml-empty">
            {loading
              ? t('assets.loadingMedia')
              : savedFolders.includes(folder) && !query
                ? t('assets.emptyFolder')
                : items.length
                  ? t('assets.noMediaMatch')
                  : t('assets.emptyLibrary')}
          </div>
        ) : (
          <MediaLibraryResults
            key={JSON.stringify([folder, selectedKind, term])}
            items={visible}
            leadingCard={workspaceCreateCard}
            folder={folder}
            folders={folders.map(node => node.path)}
            onNotice={setNotice}
            onMoved={path => {
              setFolder(path);
              setQuery('');
            }}
            onPreview={openPreview}
            onInsert={onInsert}
            onDragChange={onDragChange}
          />
        )}
      </main>
      {preview?.kind === 'script' && (
        <ScriptDetail
          folder={folder}
          key={preview.record.id}
          item={previewScript ? { ...preview, record: previewScript } : preview}
          onNotice={setNotice}
          onClose={() => setPreview(null)}
          collectionControls={collectionControls}
        />
      )}
      {preview && preview.kind !== 'script' && (
        <div ref={previewRef} tabIndex={-1} className="bml-viewer" role="dialog" aria-modal="true" aria-label={t('assets.preview')}>
          <div>
            <strong>{preview.name}</strong>
            <button onClick={() => setPreview(null)} aria-label={t('mediaPreview.close')}>
              <X size={18}/>
            </button>
          </div>
          {preview.kind === 'image' ? (
            <img src={proxyMediaUrl(preview.url)} alt={preview.name}/>
          ) : preview.kind === 'video' ? (
            <video ref={releaseCanvasPlayer} controls src={proxyMediaUrl(preview.url, { asVideo: true })}/>
          ) : (
            <audio ref={releaseCanvasPlayer} controls src={proxyMediaUrl(preview.url, { asAudio: true })}/>
          )}
          {onUseReference && preview.kind !== 'audio' && (
            <button
              className="bml-use-reference"
              onClick={() => {
                try {
                  onUseReference(preview);
                  setPreview(null);
                } catch (error) {
                  setPreviewError(error instanceof Error ? error.message : '添加参考素材失败');
                }
              }}
            >
              {t('assets.useReference')}
            </button>
          )}
          {previewError && <p role="alert">{previewError}</p>}
          {collectionControls}
          {onInsert && <button onClick={() => onInsert(preview)}>{t('assets.useMedia')}</button>}
        </div>
      )}
      {activeWorkspaceCategory && (
        <WorkspaceAssetModal
          open={creatorOpen}
          rootCategory={activeWorkspaceCategory.id}
          categoryLabel={t(activeWorkspaceCategory.labelKey)}
          initialFolder={personaAge && root === '人物' ? `${folder === '人物/男' ? '人物/男' : '人物/女'}/${personaAge}` : folder}
          accept={activeWorkspaceCategory.accept}
          onClose={() => setCreatorOpen(false)}
          onSaved={(targetFolder, message) => {
            setCreatorOpen(false);
            setNotice(message);
            setQuery('');
            if (!targetFolder.startsWith(folder + '/') && targetFolder !== folder) {
              setFolder(root);
              setPersonaAge('');
              setVoiceGender('');
              setVoiceAge('');
            }
          }}
        />
      )}
    </section>
  );
}
