import { Linking, StyleSheet, Text } from 'react-native';
import { colors, spacing, text } from '../constants/theme';

// Credit line required by Geoapify's free plan and OpenStreetMap's licence.
// Show it wherever place names, addresses or positions from the map appear.
export function MapAttribution() {
  return (
    <Text style={styles.text}>
      <Text style={styles.link} onPress={() => Linking.openURL('https://www.geoapify.com/')}>
        Powered by Geoapify
      </Text>
      {'  ·  '}
      <Text
        style={styles.link}
        onPress={() => Linking.openURL('https://www.openstreetmap.org/copyright')}
      >
        © OpenStreetMap contributors
      </Text>
    </Text>
  );
}

const styles = StyleSheet.create({
  text: {
    ...text.labelSm,
    color: colors.onSurfaceVariant,
    textAlign: 'center',
    paddingVertical: spacing.sm,
  },
  link: {
    textDecorationLine: 'underline',
  },
});
