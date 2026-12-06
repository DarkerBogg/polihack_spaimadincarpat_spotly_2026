import { StyleSheet, View } from 'react-native';
import Svg, { Polygon } from 'react-native-svg';
import { colors } from '../constants/theme';

type HomeShapesProps = {
  position: 'top' | 'bottom';
  height?: number;
};

// Angled geometric shapes from the home, credentials, and personal designs
export function HomeShapes({ position, height = 320 }: HomeShapesProps) {
  const isTop = position === 'top';
  return (
    <View
      pointerEvents="none"
      style={[styles.band, isTop ? styles.top : styles.bottom, { height }]}
    >
      <Svg width="100%" height={height} viewBox="0 0 100 100" preserveAspectRatio="none">
        {isTop ? (
          <>
            <Polygon points="0,0 82,0 0,100" fill={colors.surfaceHigh} />
            <Polygon points="82,0 100,0 100,85 47,43" fill={colors.accent} />
          </>
        ) : (
          <>
            <Polygon points="100,0 100,92 53,58" fill={colors.surfaceHigh} />
            <Polygon points="0,20 100,92 100,100 0,100" fill={colors.accent} />
          </>
        )}
      </Svg>
    </View>
  );
}

const styles = StyleSheet.create({
  band: {
    position: 'absolute',
    left: 0,
    right: 0,
  },
  top: { top: 0 },
  bottom: { bottom: 0 },
});
