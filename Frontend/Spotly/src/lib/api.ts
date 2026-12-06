import { Platform } from 'react-native';
import { File } from 'expo-file-system';
import { API_URL } from './config';
import { describeForm, devError, devLog, redact } from './log';
import { type AccountType, loadStoredSession, type Session, storeSession } from './session';

// Typed client for the receipt-reviews backend (see its README, section 3).
// Every field name below matches the backend's JSON exactly.

// ---------------------------------------------------------------------------
// Response types
// ---------------------------------------------------------------------------

export type LocationSummary = {
  business_id: number;
  name: string;
  address: string;
  city: string;
  country_code: string;
  maps_place_id: string;
  lat: number;
  lng: number;
  distance_meters?: number; // only when searching by coordinates
  review_count: number;
  average_stars: number | null; // null until the first review
  score: number;
  promoted: boolean;
};

export type Price = {
  currency: string;
  priced_reviews: number;
  min_paid: string;
  average_paid: string;
  max_paid: string;
};

export type LocationDetail = LocationSummary & {
  average_price_level: number | null;
  prices: Price[];
};

export type Review = {
  review_id: number;
  business_id: number;
  author: string;
  stars: number;
  text: string;
  price_level: number | null;
  post_date: string; // YYYY-MM-DD
  edited_at: string | null;
  total_amount: string | null;
  currency: string | null;
};

export type ReviewPage = { reviews: Review[]; next_cursor?: string };

export type Coupon = {
  code: string;
  description: string;
  discount_percent: number;
  allowed_business_ids: number[] | null; // null = any partner spot
  issued_at: string;
  expires_at: string;
  redeemed_at: string | null;
};

export type CreatedReview = { review: Review; coupons_awarded: Coupon[] };

export type User = {
  user_id: number;
  username: string;
  email: string;
  join_date: string;
  review_count: number;
};

export type BusinessAccount = {
  account_id: number;
  email: string;
  receipt_name: string;
  created_at: string;
  location_count: number;
};

export type OwnedLocation = {
  business_id: number;
  name: string;
  address: string;
  city: string;
  country_code: string;
  maps_place_id: string;
  registration_id: string;
  time_zone: string;
  lat: number;
  lng: number;
  review_count: number;
  average_stars: number | null;
  partner_until: string | null; // null = not a partner yet
  visible: boolean; // active partner, so shown in the app
};

export type PlaceCandidate = { place_id: string; name: string; address: string };

type TokenPair = {
  access_token: string;
  access_expires_at: string;
  refresh_token: string;
  refresh_expires_at: string;
  account_type: AccountType;
  account_id: number;
};

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

// Every backend error has {error: {code, message, details?}}. `message` is
// plain English meant for users; screens show it as-is.
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public details?: Record<string, unknown>
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

export function toApiError(error: unknown): ApiError {
  if (error instanceof ApiError) return error;
  // Not from the server: a bug or a device problem (camera, file access...)
  devError('unexpected error', error instanceof Error ? (error.stack ?? error.message) : error);
  const detail = __DEV__ ? `\n\n[dev] ${String(error)}` : '';
  return new ApiError(0, 'unknown', `Something went wrong. Please try again.${detail}`);
}

// ---------------------------------------------------------------------------
// Session handling
// ---------------------------------------------------------------------------

let session: Session | null = null;
const listeners = new Set<(s: Session | null) => void>();

export function getSession(): Session | null {
  return session;
}

export function subscribeSession(listener: (s: Session | null) => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

function setSession(next: Session | null) {
  session = next;
  void storeSession(next);
  listeners.forEach((listener) => listener(next));
}

// Loads the saved session at app start. The access token may have expired;
// it is refreshed on the first authenticated request.
export async function restoreSession(): Promise<Session | null> {
  session = await loadStoredSession();
  listeners.forEach((listener) => listener(session));
  return session;
}

function sessionFrom(tp: TokenPair): Session {
  return {
    accessToken: tp.access_token,
    accessExpiresAt: Date.parse(tp.access_expires_at),
    refreshToken: tp.refresh_token,
    accountType: tp.account_type,
    accountId: tp.account_id,
  };
}

// ---------------------------------------------------------------------------
// Transport
// ---------------------------------------------------------------------------

type RequestOptions = {
  method?: 'GET' | 'POST' | 'PATCH' | 'DELETE';
  json?: unknown;
  form?: FormData;
  auth?: boolean; // send the access token (and refresh it when needed)
  fresh?: boolean; // bypass HTTP caches (public reads are cacheable for 30s)
  timeoutMs?: number;
};

const DEFAULT_TIMEOUT_MS = 20_000;
// Receipt uploads run OCR on the server, which can take a while.
const UPLOAD_TIMEOUT_MS = 60_000;

async function send<T>(path: string, options: RequestOptions, token?: string): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  let body: BodyInit | undefined;
  if (options.json !== undefined) {
    headers['Content-Type'] = 'application/json';
    body = JSON.stringify(options.json);
  } else if (options.form) {
    body = options.form; // fetch sets the multipart boundary itself
  }
  if (token) headers.Authorization = `Bearer ${token}`;
  if (options.fresh) headers['Cache-Control'] = 'no-cache';

  const method = options.method ?? 'GET';
  const url = `${API_URL}${path}`;
  const started = Date.now();
  if (__DEV__) {
    let sent: unknown;
    if (options.json !== undefined) sent = redact(options.json);
    else if (options.form) sent = describeForm(options.form);
    devLog(`→ ${method} ${url}${token ? ' (signed in)' : ''}`, sent);
  }

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), options.timeoutMs ?? DEFAULT_TIMEOUT_MS);
  let response: Response;
  try {
    response = await fetch(url, { method, headers, body, signal: controller.signal });
  } catch (error) {
    const timedOut = controller.signal.aborted;
    devError(`${method} ${url} failed after ${Date.now() - started} ms: ${timedOut ? 'timed out' : 'no response'}`,
      error instanceof Error ? (error.stack ?? error.message) : error);
    let message = timedOut
      ? 'The server took too long to answer. Please try again.'
      : "Can't reach the Spotly server. Check your connection and try again.";
    // Development builds say which address failed, to spot a wrong API URL
    if (__DEV__) message += `\n\n[dev] ${method} ${url}: ${String(error)}`;
    throw new ApiError(0, timedOut ? 'timeout' : 'network', message);
  } finally {
    clearTimeout(timer);
  }

  const elapsed = Date.now() - started;
  if (response.status === 204) {
    devLog(`← ${response.status} ${method} ${path} (${elapsed} ms)`);
    return undefined as T;
  }
  let payload: unknown = null;
  try {
    payload = await response.json();
  } catch {
    // Not JSON (e.g. a proxy error page); handled below.
  }
  if (response.ok) {
    devLog(`← ${response.status} ${method} ${path} (${elapsed} ms)`);
  } else {
    devError(`← ${response.status} ${method} ${path} (${elapsed} ms)`, redact(payload));
  }
  if (!response.ok) {
    const err = (payload as { error?: { code?: string; message?: string; details?: Record<string, unknown> } })
      ?.error;
    throw new ApiError(
      response.status,
      err?.code ?? 'http_error',
      err?.message ?? `The server answered with an error (${response.status}).`,
      err?.details
    );
  }
  return payload as T;
}

// One refresh at a time, shared by every request that needs it.
let refreshing: Promise<Session> | null = null;

function refreshSession(): Promise<Session> {
  if (!refreshing) {
    refreshing = (async () => {
      const current = session;
      if (!current) throw new ApiError(401, 'login_required', 'Please sign in first.');
      try {
        const tp = await send<TokenPair>('/auth/refresh', {
          method: 'POST',
          json: { refresh_token: current.refreshToken },
        });
        const next = sessionFrom(tp);
        setSession(next);
        devLog('session refreshed');
        return next;
      } catch (error) {
        devError('session refresh failed', error instanceof ApiError ? `${error.status} ${error.code}` : error);
        // A rejected refresh token means the login is over. Network errors
        // keep the session so the user is not signed out by a bad signal.
        if (error instanceof ApiError && error.status === 401) {
          setSession(null);
          throw new ApiError(401, 'session_expired', 'Your session has expired. Please sign in again.');
        }
        throw error;
      }
    })().finally(() => {
      refreshing = null;
    });
  }
  return refreshing;
}

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  if (!options.auth) return send<T>(path, options);

  let current = session;
  if (!current) throw new ApiError(401, 'login_required', 'Please sign in first.');
  // Refresh shortly before expiry rather than waiting for a 401.
  if (current.accessExpiresAt - Date.now() < 30_000) {
    current = await refreshSession();
  }
  try {
    return await send<T>(path, options, current.accessToken);
  } catch (error) {
    if (error instanceof ApiError && error.status === 401 && error.code === 'invalid_token') {
      const renewed = await refreshSession();
      return send<T>(path, options, renewed.accessToken);
    }
    if (error instanceof ApiError && error.status === 401 && error.code === 'account_inactive') {
      setSession(null);
    }
    throw error;
  }
}

// ---------------------------------------------------------------------------
// Photos (multipart uploads)
// ---------------------------------------------------------------------------

// What expo-image-picker returns, reduced to what an upload needs.
export type PickedPhoto = {
  uri: string;
  mimeType?: string | null;
  fileName?: string | null;
  file?: Blob | null; // web only
};

async function appendPhoto(form: FormData, field: string, photo: PickedPhoto) {
  // The backend accepts JPEG and PNG only.
  const type = photo.mimeType === 'image/png' ? 'image/png' : 'image/jpeg';
  const name = photo.fileName || (type === 'image/png' ? 'receipt.png' : 'receipt.jpg');
  if (Platform.OS === 'web') {
    const blob = photo.file ?? (await (await fetch(photo.uri)).blob());
    form.append(field, blob, name);
  } else if (process.env.EXPO_PUBLIC_USE_RN_FETCH === '1') {
    // React Native's own fetch (opted back in) reads a local file from {uri, name, type}.
    form.append(field, { uri: photo.uri, name, type } as unknown as Blob);
  } else {
    // Since SDK 58 the global fetch on Android/iOS is expo/fetch, which only
    // uploads real Blobs. expo-file-system's File is a Blob backed by the file.
    form.append(field, new File(photo.uri), name);
  }
}

// ---------------------------------------------------------------------------
// Public: locations and reviews
// ---------------------------------------------------------------------------

export type SearchArea = { lat: number; lng: number; radiusMeters?: number } | { city: string };

export async function searchLocations(area: SearchArea, query = ''): Promise<LocationSummary[]> {
  const params = new URLSearchParams();
  if ('city' in area) {
    params.set('city', area.city);
  } else {
    params.set('lat', String(area.lat));
    params.set('lng', String(area.lng));
    if (area.radiusMeters) params.set('radius_m', String(Math.round(area.radiusMeters)));
  }
  if (query.trim()) params.set('q', query.trim());
  const res = await request<{ locations: LocationSummary[] }>(`/locations?${params}`);
  return res.locations;
}

export function getLocation(id: number, fresh = false): Promise<LocationDetail> {
  return request<LocationDetail>(`/locations/${id}`, { fresh });
}

export function getLocationReviews(id: number, cursor?: string, fresh = false): Promise<ReviewPage> {
  const params = new URLSearchParams({ limit: '10' });
  if (cursor) params.set('cursor', cursor);
  return request<ReviewPage>(`/locations/${id}/reviews?${params}`, { fresh });
}

// ---------------------------------------------------------------------------
// Authentication
// ---------------------------------------------------------------------------

async function startSession(path: string, json: unknown): Promise<Session> {
  const tp = await send<TokenPair>(path, { method: 'POST', json });
  const next = sessionFrom(tp);
  setSession(next);
  return next;
}

export function registerUser(username: string, email: string, password: string) {
  return startSession('/auth/users/register', { username, email, password });
}

// receiptName is the company's legal name exactly as printed on its receipts.
export function registerBusiness(email: string, password: string, receiptName: string) {
  return startSession('/auth/businesses/register', { email, password, receipt_name: receiptName });
}

// Users may sign in with username or email; businesses with email.
export function login(accountType: AccountType, loginName: string, password: string) {
  return startSession('/auth/login', { account_type: accountType, login: loginName, password });
}

export async function logout(): Promise<void> {
  const current = session;
  setSession(null);
  if (!current) return;
  try {
    await send('/auth/logout', { method: 'POST', json: { refresh_token: current.refreshToken, all: false } });
  } catch {
    // Already signed out locally; the server session expires on its own.
  }
}

// ---------------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------------

export function getMe(): Promise<User> {
  return request<User>('/me', { auth: true });
}

export async function getMyCoupons(): Promise<Coupon[]> {
  const res = await request<{ coupons: Coupon[] }>('/me/coupons', { auth: true });
  return res.coupons;
}

export async function createReview(input: {
  businessId: number;
  stars: number;
  text: string;
  receipt: PickedPhoto;
}): Promise<CreatedReview> {
  const form = new FormData();
  form.append('business_id', String(input.businessId));
  form.append('stars', String(input.stars));
  form.append('review_text', input.text);
  await appendPhoto(form, 'receipt', input.receipt);
  return request<CreatedReview>('/reviews', {
    method: 'POST',
    form,
    auth: true,
    timeoutMs: UPLOAD_TIMEOUT_MS,
  });
}

// ---------------------------------------------------------------------------
// Business accounts
// ---------------------------------------------------------------------------

export function getBusinessMe(): Promise<BusinessAccount> {
  return request<BusinessAccount>('/business/me', { auth: true });
}

export async function getOwnedLocations(): Promise<OwnedLocation[]> {
  const res = await request<{ locations: OwnedLocation[] }>('/business/locations', { auth: true });
  return res.locations;
}

export async function searchPlaces(
  query: string,
  near?: { lat: number; lng: number } | null
): Promise<PlaceCandidate[]> {
  const params = new URLSearchParams({ q: query.trim() });
  if (near) {
    params.set('lat', String(near.lat));
    params.set('lng', String(near.lng));
  }
  const res = await request<{ places: PlaceCandidate[] }>(`/business/places?${params}`, { auth: true });
  return res.places;
}

export async function claimLocation(input: {
  placeId: string;
  registrationId?: string;
  receipt: PickedPhoto;
}): Promise<OwnedLocation> {
  const form = new FormData();
  form.append('place_id', input.placeId);
  if (input.registrationId?.trim()) form.append('registration_id', input.registrationId.trim());
  await appendPhoto(form, 'receipt', input.receipt);
  return request<OwnedLocation>('/business/locations', {
    method: 'POST',
    form,
    auth: true,
    timeoutMs: UPLOAD_TIMEOUT_MS,
  });
}

export function removeLocation(id: number): Promise<{ deleted: boolean; detached: boolean }> {
  return request(`/business/locations/${id}`, { method: 'DELETE', auth: true });
}

export function redeemCoupon(code: string, businessId: number): Promise<Coupon> {
  return request<Coupon>('/business/coupons/redeem', {
    method: 'POST',
    json: { code, business_id: businessId },
    auth: true,
  });
}
