import type { TextStyle, ViewStyle } from 'react-native';
// Colors from the Stitch design system (Midnight Ink & Electric Mint)
export const colors = {
  accent: '#00A878',
  brandInk: '#13293D',
  primary: '#001426',
  mint: '#78FAC3',
  mintText: '#007351',
  secondary: '#006C4C',
  surface: '#F7F9FC',
  surfaceLowest: '#FFFFFF',
  surfaceLow: '#F2F4F7',
  surfaceHigh: '#E6E8EB',
  onSurface: '#191C1E',
  onSurfaceVariant: '#43474C',
  outline: '#74777D',
  outlineVariant: '#C3C6CD',
  danger: '#B91C1C',
  white: '#FFFFFF',
};

// Family names must match the keys passed to useFonts() in app/_layout.tsx
export const fonts = {
  display: 'PlusJakartaSans_800ExtraBold',
  headline: 'PlusJakartaSans_700Bold',
  title: 'PlusJakartaSans_600SemiBold',
  body: 'InstrumentSans_400Regular',
  bodyMedium: 'InstrumentSans_500Medium',
  label: 'InstrumentSans_600SemiBold',
  mono: 'SplineSansMono_500Medium',
};

// Spacing scale from the design. pageMargin is the horizontal margin on every screen.
export const spacing = { xs: 4, sm: 8, md: 16, lg: 24, xl: 32, section: 48, pageMargin: 24 };

export const radius = { sm: 4, base: 12, md: 16, lg: 20, xl: 24, full: 9999 };

export const text: Record<string, TextStyle> = {
  display: { fontFamily: fonts.display, fontSize: 32, lineHeight: 38, letterSpacing: -0.8 },
  headline: { fontFamily: fonts.headline, fontSize: 28, lineHeight: 34, letterSpacing: -0.4 },
  headlineMd: { fontFamily: fonts.headline, fontSize: 24, lineHeight: 30, letterSpacing: -0.3 },
  title: { fontFamily: fonts.title, fontSize: 20, lineHeight: 26, letterSpacing: -0.2 },
  bodyLg: { fontFamily: fonts.bodyMedium, fontSize: 16, lineHeight: 24, letterSpacing: 0 },
  bodyMd: { fontFamily: fonts.body, fontSize: 14, lineHeight: 20, letterSpacing: 0 },
  labelLg: { fontFamily: fonts.label, fontSize: 14, lineHeight: 20, letterSpacing: 0.1 },
  labelSm: { fontFamily: fonts.mono, fontSize: 12, lineHeight: 16, letterSpacing: 0.4 },
  buttonLabel: { fontFamily: fonts.label, fontSize: 16, lineHeight: 24, letterSpacing: 0.1 },
};

// The rounded input pill used across screens
export const pill: { base: ViewStyle } = {
  base: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.sm,
    backgroundColor: colors.surfaceLowest,
    borderWidth: 1,
    borderColor: colors.outline,
    borderRadius: radius.full,
    paddingHorizontal: spacing.lg,
    paddingVertical: spacing.sm,
  },
};
