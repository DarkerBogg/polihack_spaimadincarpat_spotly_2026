import { ActivityIndicator, StyleSheet, Text, View } from 'react-native';
import { colors, spacing, text } from '../constants/theme';
import { PillButton } from './Chrome';

type StateMessageProps = {
  loading?: boolean;
  message?: string;
  onRetry?: () => void;
  retryLabel?: string;
};

// Centered spinner, empty-state or error text, with an optional retry button
export function StateMessage({ loading, message, onRetry, retryLabel = 'Try again' }: StateMessageProps) {
  return (
    <View style={styles.wrap}>
      {loading && <ActivityIndicator color={colors.accent} size="large" />}
      {message ? <Text style={styles.message}>{message}</Text> : null}
      {onRetry && !loading && <PillButton label={retryLabel} onPress={onRetry} centered />}
    </View>
  );
}

const styles = StyleSheet.create({
  wrap: {
    alignItems: 'stretch',
    gap: spacing.md,
    paddingVertical: spacing.xl,
  },
  message: {
    ...text.bodyLg,
    color: colors.onSurfaceVariant,
    textAlign: 'center',
  },
});
