import { useCallback, useEffect, useState } from 'react';

const CREATOR_PROFILE_KEY = 'beike_creator_profile';
const CREATOR_PROFILE_EVENT = 'beike-creator-profile';
export const CREATOR_NAME_LIMIT = 24;
export const CREATOR_SIGNATURE_LIMIT = 48;

export type CreatorProfile = {
  name: string;
  signature: string;
  avatar?: string;
};

const DEFAULT_CREATOR_PROFILE: CreatorProfile = {
  name: '',
  signature: '',
};

export function readCreatorProfile(): CreatorProfile {
  if (typeof window === 'undefined') return DEFAULT_CREATOR_PROFILE;
  try {
    const parsed = JSON.parse(localStorage.getItem(CREATOR_PROFILE_KEY) || '');
    if (!parsed || typeof parsed !== 'object') return DEFAULT_CREATOR_PROFILE;
    const name = typeof parsed.name === 'string' ? parsed.name.trim().slice(0, CREATOR_NAME_LIMIT) : '';
    const signature = typeof parsed.signature === 'string' ? parsed.signature.trim().slice(0, CREATOR_SIGNATURE_LIMIT) : '';
    return {
      name,
      signature,
      avatar: typeof parsed.avatar === 'string' ? parsed.avatar : undefined,
    };
  } catch {
    return DEFAULT_CREATOR_PROFILE;
  }
}

function writeCreatorProfile(profile: CreatorProfile) {
  const next: CreatorProfile = {
    name: profile.name.trim().slice(0, CREATOR_NAME_LIMIT),
    signature: profile.signature.trim().slice(0, CREATOR_SIGNATURE_LIMIT),
    avatar: profile.avatar,
  };
  localStorage.setItem(CREATOR_PROFILE_KEY, JSON.stringify(next));
  window.dispatchEvent(new Event(CREATOR_PROFILE_EVENT));
  return next;
}

export function useCreatorProfile() {
  const [profile, setProfile] = useState<CreatorProfile>(readCreatorProfile);

  useEffect(() => {
    const sync = () => setProfile(readCreatorProfile());
    window.addEventListener(CREATOR_PROFILE_EVENT, sync);
    window.addEventListener('storage', sync);
    return () => {
      window.removeEventListener(CREATOR_PROFILE_EVENT, sync);
      window.removeEventListener('storage', sync);
    };
  }, []);

  const saveProfile = useCallback((next: CreatorProfile) => {
    setProfile(writeCreatorProfile(next));
  }, []);

  return { profile, saveProfile };
}
