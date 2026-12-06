import { StyleSheet, Text, View } from 'react-native';
import Svg, { Circle, Line } from 'react-native-svg';
import { colors, fonts } from '../constants/theme';

type LogoProps = { size?: number };

// "Sp" + magnifying glass + "tly", matching the Spotly wordmark in the design
export function Logo({ size = 32 }: LogoProps) {
  const iconWidth = size * 0.8;
  const iconHeight = size * 0.875;
  const textStyle = {
    fontFamily: fonts.display,
    fontSize: size,
    lineHeight: size * 1.2,
    color: colors.primary,
  };

  return (
    <View accessible accessibilityLabel="Spotly" style={styles.row}>
      <Text style={textStyle}>Sp</Text>
      <Svg width={iconWidth} height={iconHeight} viewBox="0 0 26 28" style={styles.icon}>
        <Circle cx={11.5} cy={12.5} r={7.5} stroke={colors.accent} strokeWidth={4.2} fill={colors.white} />
        <Line
          x1={17.2}
          y1={18.2}
          x2={24.5}
          y2={25.5}
          stroke={colors.brandInk}
          strokeWidth={4.2}
          strokeLinecap="round"
        />
      </Svg>
      <Text style={textStyle}>tly</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: 'row', alignItems: 'center' },
  icon: { marginHorizontal: 1, marginTop: 4 },
});
