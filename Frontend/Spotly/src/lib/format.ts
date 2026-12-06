// Display helpers for API values.

export function formatDistance(meters: number): string {
  if (meters < 1000) return `${Math.round(meters / 10) * 10} m`;
  return `${(meters / 1000).toFixed(1)} km`;
}

export function formatReviewCount(count: number): string {
  if (count === 0) return 'No reviews yet';
  return count === 1 ? '1 review' : `${count} reviews`;
}

// "2026-12-31T21:59:59Z" -> "31 Dec 2026" in the phone's locale
export function formatDate(value: string): string {
  // Plain dates ("2026-12-06") are calendar days, not UTC midnight
  const day = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  const date = day ? new Date(Number(day[1]), Number(day[2]) - 1, Number(day[3])) : new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
}

// Opens the spot's position in the phone's maps app: Apple Maps on iOS,
// Google Maps elsewhere. Plain links, so no maps API key is involved.
export function mapsUrl(name: string, lat: number, lng: number, platform: string): string {
  const ll = `${lat},${lng}`;
  if (platform === 'ios') {
    return `https://maps.apple.com/?${new URLSearchParams({ ll, q: name })}`;
  }
  return `https://www.google.com/maps/search/?${new URLSearchParams({ api: '1', query: ll })}`;
}
