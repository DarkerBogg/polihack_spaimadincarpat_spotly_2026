import { Pressable, StyleSheet, Text } from 'react-native';
import { useRouter } from 'expo-router';
import { colors, spacing, text } from '../constants/theme';

// "Open dev log" link, shown only in development builds
export function DevLogLink() {
  const router = useRouter();
  if (!__DEV__) return null;
  return (
    <Pressable onPress={() => router.push('/logs')} accessibilityRole="button" hitSlop={6}>
      <Text style={styles.link}>Open dev log</Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  link: {
    ...text.labelSm,
    color: colors.onSurfaceVariant,
    textAlign: 'center',
    textDecorationLine: 'underline',
    paddingVertical: spacing.xs,
  },
});
