// Development logging. Lines go to React Native DevTools (press j in the
// terminal running `npx expo start`, Console tab), to that terminal where
// the Expo version still streams logs, and to the in-app log screen
// (app/logs.tsx). Production builds log nothing.

// Fields whose values are never printed
const SECRET_KEYS = new Set(['password', 'new_password', 'current_password', 'refresh_token', 'access_token']);

// Copies a JSON body with secrets masked, so it can be logged safely.
export function redact(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(redact);
  if (value && typeof value === 'object') {
    return Object.fromEntries(
      Object.entries(value as Record<string, unknown>).map(([key, v]) => [
        key,
        SECRET_KEYS.has(key) ? '***' : redact(v),
      ])
    );
  }
  return value;
}

// Describes a multipart form: text fields in full, files by type and size.
export function describeForm(form: FormData): Record<string, string> {
  const out: Record<string, string> = {};
  const entries = (form as unknown as { entries?: () => Iterable<[string, unknown]> }).entries?.();
  if (!entries) return { form: '(fields not inspectable)' };
  for (const [key, value] of entries) {
    if (typeof value === 'string') {
      out[key] = value.length > 60 ? `${value.slice(0, 60)}… (${value.length} chars)` : value;
    } else if (value && typeof value === 'object') {
      const file = value as { size?: number; type?: string; uri?: string; name?: string };
      const size = typeof file.size === 'number' ? `${Math.round(file.size / 1024)} KB` : '? KB';
      out[key] = `[file ${file.name ?? ''} ${file.type ?? ''} ${size}${file.uri ? ` ${file.uri}` : ''}]`;
    }
  }
  return out;
}

// The most recent log lines, kept in memory for the in-app log screen
// (app/logs.tsx). Development builds only.
export type LogEntry = { time: string; level: 'info' | 'error'; message: string; details?: string };

const MAX_ENTRIES = 300;
const entries: LogEntry[] = [];
const listeners = new Set<() => void>();

function format(details: unknown): string | undefined {
  if (details === undefined || details === '') return undefined;
  if (typeof details === 'string') return details;
  try {
    return JSON.stringify(details, null, 2);
  } catch {
    return String(details);
  }
}

function record(level: LogEntry['level'], message: string, details?: unknown) {
  const now = new Date();
  const time = `${now.toTimeString().slice(0, 8)}.${String(now.getMilliseconds()).padStart(3, '0')}`;
  entries.push({ time, level, message, details: format(details) });
  if (entries.length > MAX_ENTRIES) entries.splice(0, entries.length - MAX_ENTRIES);
  listeners.forEach((listener) => listener());
}

export function getLogEntries(): readonly LogEntry[] {
  return entries;
}

export function clearLogEntries() {
  entries.length = 0;
  listeners.forEach((listener) => listener());
}

export function subscribeLog(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

// Plain text of the whole log, for copying or sharing
export function logAsText(): string {
  return entries
    .map((e) => `${e.time} ${e.level === 'error' ? '✖ ' : ''}${e.message}${e.details ? `\n${e.details}` : ''}`)
    .join('\n');
}

export function devLog(message: string, details?: unknown) {
  if (!__DEV__) return;
  record('info', message, details);
  if (details === undefined) console.log(`[spotly] ${message}`);
  else console.log(`[spotly] ${message}`, details);
}

// Uses console.log, not console.warn/error: those also pop up banners over
// the app in development, which would cover the screen being tested.
export function devError(message: string, details?: unknown) {
  if (!__DEV__) return;
  record('error', message, details);
  console.log(`[spotly] ✖ ${message}`, details ?? '');
}
