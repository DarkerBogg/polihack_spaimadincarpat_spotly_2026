import { Platform } from 'react-native';
import Constants from 'expo-constants';
import { devLog } from './log';

// Port the Go backend listens on (server.addr in its config.jsonc).
const DEV_API_PORT = 8080;

// Where the receipt-reviews backend lives.
//
// 1. EXPO_PUBLIC_API_URL wins when set (put it in a .env file), e.g.
//      EXPO_PUBLIC_API_URL=https://api.spotly.app
// 2. Otherwise, in development, the backend is assumed to run on the same
//    computer as the Expo dev server, so the phone (Expo Go) reaches it at
//    the dev server's LAN address on port 8080.
function resolveBaseUrl(): string {
  const fromEnv = process.env.EXPO_PUBLIC_API_URL;
  if (fromEnv) return fromEnv.replace(/\/+$/, '');

  let host = Constants.expoConfig?.hostUri?.split(':')[0];
  if (!host && Platform.OS === 'web' && typeof window !== 'undefined') {
    host = window.location.hostname;
  }
  host = host || 'localhost';
  // The Android emulator reaches the host computer at 10.0.2.2, not localhost.
  if (Platform.OS === 'android' && (host === 'localhost' || host === '127.0.0.1')) {
    host = '10.0.2.2';
  }
  return `http://${host}:${DEV_API_PORT}`;
}

export const API_BASE_URL = resolveBaseUrl();
export const API_URL = `${API_BASE_URL}/v1`;

devLog(`API: ${API_URL} (${process.env.EXPO_PUBLIC_API_URL ? 'from EXPO_PUBLIC_API_URL' : 'dev server host'})`);
