import { type ReactNode, useEffect, useRef } from 'react';
import { Animated, Easing, StyleSheet, View } from 'react-native';
import { colors } from '../constants/theme';

// Timings from the Stitch splash and success screens.
// Each strip has a duration and delay, listed from top strip to bottom strip.
const OFFSET = 900;
const ENTER_TL = [
  { duration: 900, delay: 0 },
  { duration: 1050, delay: 140 },
  { duration: 1200, delay: 280 },
];
const ENTER_BR = [
  { duration: 1200, delay: 280 },
  { duration: 1050, delay: 140 },
  { duration: 900, delay: 0 },
];
const EXIT_TL = [
  { duration: 1200, delay: 0 },
  { duration: 1350, delay: 140 },
  { duration: 1500, delay: 280 },
];
const EXIT_BR = [
  { duration: 1500, delay: 280 },
  { duration: 1350, delay: 140 },
  { duration: 1200, delay: 0 },
];

const SLIDE_EASE = Easing.bezier(0.22, 1, 0.36, 1);
const POP_EASE = Easing.bezier(0.34, 1.56, 0.64, 1);
const FADE_EASE = Easing.bezier(0.6, -0.28, 0.74, 0.05);

const TL_COLORS = [colors.brandInk, colors.accent, colors.mint];
const BR_COLORS = [colors.mint, colors.accent, colors.brandInk];

type DiagonalStageProps = {
  children: ReactNode;
  exiting?: boolean;
  finalScale?: number;
  onEntered?: () => void;
  onExited?: () => void;
};

// Full-screen stage with the diagonal strips sliding in, then the content popping in.
// Set exiting to true to slide the strips out and fade the content away.
export function DiagonalStage({
  children,
  exiting = false,
  finalScale = 1.58,
  onEntered,
  onExited,
}: DiagonalStageProps) {
  const topLeft = useRef([0, 1, 2].map(() => new Animated.Value(-OFFSET))).current;
  const bottomRight = useRef([0, 1, 2].map(() => new Animated.Value(OFFSET))).current;
  const scale = useRef(new Animated.Value(0.5)).current;
  const opacity = useRef(new Animated.Value(0)).current;

  useEffect(() => {
    Animated.parallel([
      ...ENTER_TL.map((t, i) =>
        Animated.timing(topLeft[i], {
          toValue: 0,
          duration: t.duration,
          delay: t.delay,
          easing: SLIDE_EASE,
          useNativeDriver: true,
        })
      ),
      ...ENTER_BR.map((t, i) =>
        Animated.timing(bottomRight[i], {
          toValue: 0,
          duration: t.duration,
          delay: t.delay,
          easing: SLIDE_EASE,
          useNativeDriver: true,
        })
      ),
      Animated.timing(scale, {
        toValue: finalScale,
        duration: 600,
        easing: POP_EASE,
        useNativeDriver: true,
      }),
      Animated.timing(opacity, { toValue: 1, duration: 600, useNativeDriver: true }),
    ]).start();

    const timer = setTimeout(() => onEntered?.(), 600);
    return () => clearTimeout(timer);
    // Runs once on mount
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!exiting) return;
    Animated.parallel([
      ...EXIT_TL.map((t, i) =>
        Animated.timing(topLeft[i], {
          toValue: -OFFSET,
          duration: t.duration,
          delay: t.delay,
          easing: SLIDE_EASE,
          useNativeDriver: true,
        })
      ),
      ...EXIT_BR.map((t, i) =>
        Animated.timing(bottomRight[i], {
          toValue: OFFSET,
          duration: t.duration,
          delay: t.delay,
          easing: SLIDE_EASE,
          useNativeDriver: true,
        })
      ),
      Animated.timing(scale, { toValue: 0, duration: 1400, easing: FADE_EASE, useNativeDriver: true }),
      Animated.timing(opacity, { toValue: 0, duration: 1400, easing: FADE_EASE, useNativeDriver: true }),
    ]).start(({ finished }) => {
      if (finished) onExited?.();
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [exiting]);

  return (
    <View style={styles.stage}>
      <StripGroup side="topLeft" values={topLeft} stripColors={TL_COLORS} />
      <StripGroup side="bottomRight" values={bottomRight} stripColors={BR_COLORS} />
      <Animated.View style={[styles.content, { opacity, transform: [{ scale }] }]}>
        {children}
      </Animated.View>
    </View>
  );
}

function StripGroup({
  side,
  values,
  stripColors,
}: {
  side: 'topLeft' | 'bottomRight';
  values: Animated.Value[];
  stripColors: string[];
}) {
  return (
    <View
      pointerEvents="none"
      style={[styles.group, side === 'topLeft' ? styles.groupTopLeft : styles.groupBottomRight]}
    >
      {values.map((value, i) => (
        <Animated.View
          key={i}
          style={[
            styles.strip,
            { backgroundColor: stripColors[i], transform: [{ translateX: value }] },
          ]}
        />
      ))}
    </View>
  );
}

const styles = StyleSheet.create({
  stage: {
    flex: 1,
    overflow: 'hidden',
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: colors.surface,
  },
  group: {
    position: 'absolute',
    width: 900,
    height: 300,
    flexDirection: 'column',
    transform: [{ rotate: '-45deg' }],
  },
  groupTopLeft: { top: -46, left: -346 },
  groupBottomRight: { bottom: -46, right: -346 },
  strip: {
    width: '100%',
    height: 100,
  },
  content: {
    alignItems: 'center',
    justifyContent: 'center',
    gap: 4,
  },
});
