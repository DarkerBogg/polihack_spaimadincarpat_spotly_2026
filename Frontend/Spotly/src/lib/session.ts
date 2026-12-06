import { Platform } from 'react-native';
import * as SecureStore from 'expo-secure-store';

export type AccountType = 'user' | 'business';

// A signed-in session, as returned by register/login/refresh.
export type Session = {
  accessToken: string;
  accessExpiresAt: number; // epoch ms
  refreshToken: string;
  accountType: AccountType;
  accountId: number;
};

const KEY = 'spotly.session';

// Sessions are kept in the device keychain/keystore. SecureStore has no web
// version, so the web build falls back to localStorage.
export async function loadStoredSession(): Promise<Session | null> {
  try {
    const raw =
      Platform.OS === 'web'
        ? globalThis.localStorage?.getItem(KEY) ?? null
        : await SecureStore.getItemAsync(KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Session;
    return parsed.refreshToken && parsed.accountType ? parsed : null;
  } catch {
    return null;
  }
}

export async function storeSession(session: Session | null): Promise<void> {
  try {
    if (Platform.OS === 'web') {
      if (session) globalThis.localStorage?.setItem(KEY, JSON.stringify(session));
      else globalThis.localStorage?.removeItem(KEY);
      return;
    }
    if (session) await SecureStore.setItemAsync(KEY, JSON.stringify(session));
    else await SecureStore.deleteItemAsync(KEY);
  } catch {
    // Storage can fail (e.g. private browsing). The session still works
    // until the app is closed, so there is nothing more useful to do.
  }
}
