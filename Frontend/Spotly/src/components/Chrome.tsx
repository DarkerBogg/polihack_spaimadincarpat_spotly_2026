import { type ComponentProps, type ReactNode } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import Svg, { Polygon } from 'react-native-svg';
import { MaterialIcons } from '@expo/vector-icons';
import { colors, pill, radius, spacing, text } from '../constants/theme';
import { Logo } from './Logo';

export type IconName = ComponentProps<typeof MaterialIcons>['name'];

// Diagonal mint wedges behind the title bar
function TitleWedges() {
  return (
    <Svg style={StyleSheet.absoluteFill} viewBox="0 0 100 100" preserveAspectRatio="none">
      <Polygon points="38,0 100,0 100,100 56,100" fill={colors.mint} />
      <Polygon points="58,0 100,0 100,100 74,100" fill={colors.accent} />
    </Svg>
  );
}

function LocationPill({ city }: { city: string }) {
  return (
    <View style={styles.locationPill}>
      <MaterialIcons name="location-on" size={16} color={colors.mintText} />
      <Text style={styles.locationText} numberOfLines={1}>
        {city || 'Choose location'}
      </Text>
    </View>
  );
}

// Top title bar with the logo. Pass a city to also show the location pill.
export function HeaderBar({ city }: { city?: string }) {
  return (
    <View style={styles.headerShadow}>
      <View style={styles.headerClip}>
        <TitleWedges />
        <View style={styles.headerRow}>
          <Logo size={32} />
          {city !== undefined && <LocationPill city={city} />}
        </View>
      </View>
    </View>
  );
}

export function IconButton({
  icon,
  label,
  onPress,
}: {
  icon: IconName;
  label: string;
  onPress: () => void;
}) {
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label}
      onPress={onPress}
      style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
    >
      <MaterialIcons name={icon} size={20} color={colors.primary} />
    </Pressable>
  );
}

type TitleRowProps = {
  onBack: () => void;
  backLabel: string;
  title?: string;
  icon?: IconName;
  children?: ReactNode;
};

// Back button + rounded title pill. Pass children to put an input inside the pill instead of a title.
export function TitleRow({ onBack, backLabel, title, icon, children }: TitleRowProps) {
  return (
    <View style={styles.titleRow}>
      <IconButton icon="arrow-back" label={backLabel} onPress={onBack} />
      <View style={styles.titlePill}>
        {children ?? (
          <>
            <Text style={styles.titleText} numberOfLines={1}>
              {title}
            </Text>
            {icon && <MaterialIcons name={icon} size={24} color={colors.primary} />}
          </>
        )}
      </View>
    </View>
  );
}

type PillButtonProps = {
  label: string;
  onPress: () => void;
  icon?: IconName;
  trailingIcon?: IconName;
  centered?: boolean;
  disabled?: boolean;
};

// Mint pill button with optional leading icon and trailing arrow
export function PillButton({
  label,
  onPress,
  icon,
  trailingIcon = 'arrow-forward',
  centered = false,
  disabled = false,
}: PillButtonProps) {
  return (
    <Pressable
      accessibilityRole="button"
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [
        styles.pillButton,
        centered && styles.pillButtonCentered,
        pressed && styles.pressed,
        disabled && styles.disabled,
      ]}
    >
      <View style={styles.pillButtonContent}>
        {icon && <MaterialIcons name={icon} size={24} color={colors.primary} />}
        <Text style={styles.pillButtonLabel}>{label}</Text>
      </View>
      {!centered && <MaterialIcons name={trailingIcon} size={20} color={colors.primary} />}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  headerShadow: {
    backgroundColor: colors.surfaceLow,
    shadowColor: colors.brandInk,
    shadowOpacity: 0.14,
    shadowRadius: 14,
    shadowOffset: { width: 0, height: 10 },
    elevation: 6,
  },
  headerClip: {
    overflow: 'hidden',
    backgroundColor: colors.surfaceLow,
  },
  headerRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.lg,
    paddingHorizontal: spacing.pageMargin,
    paddingVertical: spacing.md,
  },
  locationPill: {
    flex: 1,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: spacing.xs,
    backgroundColor: colors.surfaceLowest,
    borderWidth: 1,
    borderColor: colors.outlineVariant,
    borderRadius: radius.full,
    paddingHorizontal: spacing.md,
    paddingVertical: spacing.xs,
  },
  locationText: {
    ...text.labelSm,
    color: colors.primary,
    flexShrink: 1,
  },
  iconButton: {
    width: 44,
    height: 44,
    borderRadius: radius.full,
    borderWidth: 1,
    borderColor: colors.primary,
    backgroundColor: colors.mint,
    alignItems: 'center',
    justifyContent: 'center',
  },
  titleRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.sm,
    paddingHorizontal: spacing.pageMargin,
    paddingTop: spacing.md,
    paddingBottom: spacing.sm,
  },
  titlePill: {
    ...pill.base,
    flex: 1,
    justifyContent: 'space-between',
  },
  titleText: {
    ...text.bodyLg,
    color: colors.onSurface,
    flex: 1,
  },
  pillButton: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: spacing.sm,
    backgroundColor: colors.mint,
    borderWidth: 1,
    borderColor: colors.primary,
    borderRadius: radius.full,
    paddingHorizontal: spacing.lg,
    paddingVertical: 10,
  },
  pillButtonCentered: {
    justifyContent: 'center',
  },
  pillButtonContent: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.sm,
    flexShrink: 1,
  },
  pillButtonLabel: {
    ...text.buttonLabel,
    color: colors.primary,
  },
  pressed: {
    opacity: 0.8,
  },
  disabled: {
    opacity: 0.5,
  },
});
