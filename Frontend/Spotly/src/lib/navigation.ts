import type { Href, useRouter } from 'expo-router';

type AppRouter = ReturnType<typeof useRouter>;

// Go back if this screen has history (so the previous screen is restored),
// otherwise go to a known fallback screen.
export function goBackOr(router: AppRouter, fallback: Href) {
  if (router.canGoBack()) {
    router.back();
  } else {
    router.replace(fallback);
  }
}
