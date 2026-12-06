import { Pressable, StyleSheet, View } from 'react-native';
import { MaterialIcons } from '@expo/vector-icons';
import { colors } from '../constants/theme';

type StarsProps = {
  rating: number;
  size?: number;
  onChange?: (value: number) => void;
};

// Five stars, filled up to the rounded rating. Pass onChange to make them tappable.
export function Stars({ rating, size = 16, onChange }: StarsProps) {
  const filledCount = Math.round(rating);

  return (
    <View style={styles.row}>
      {[1, 2, 3, 4, 5].map((value) => {
        const star = (
          <MaterialIcons
            name="star"
            size={size}
            color={value <= filledCount ? colors.accent : colors.outlineVariant}
          />
        );
        if (!onChange) {
          return <View key={value}>{star}</View>;
        }
        return (
          <Pressable
            key={value}
            onPress={() => onChange(value)}
            hitSlop={6}
            accessibilityRole="button"
            accessibilityLabel={`${value} ${value === 1 ? 'star' : 'stars'}`}
          >
            {star}
          </Pressable>
        );
      })}
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: 'row', alignItems: 'center' },
});
