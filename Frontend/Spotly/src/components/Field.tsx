import { StyleSheet, Text, TextInput, type TextInputProps, View } from 'react-native';
import { colors, pill, spacing, text } from '../constants/theme';

type FieldProps = TextInputProps & { label: string };

// Label above a rounded text input
export function Field({ label, style, ...inputProps }: FieldProps) {
  return (
    <View style={styles.wrap}>
      <Text style={styles.label}>{label}</Text>
      <TextInput
        placeholderTextColor={colors.onSurfaceVariant}
        {...inputProps}
        style={[styles.input, style]}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  wrap: {
    gap: spacing.xs,
  },
  label: {
    ...text.title,
    color: colors.primary,
    paddingLeft: spacing.md,
  },
  input: {
    ...pill.base,
    ...text.bodyLg,
    color: colors.onSurface,
    paddingVertical: 10,
    gap: 0,
  },
});
