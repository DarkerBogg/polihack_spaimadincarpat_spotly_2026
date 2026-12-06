import { useEffect, useRef } from 'react';
import { Animated, Dimensions, Easing, StyleSheet, View } from 'react-native';

const { width, height } = Dimensions.get('window');
const COLORS = ['#13293D', '#00A878', '#78FAC3'];
const COUNT = 56;

// Burst of confetti from both sides of the screen, played once when fire becomes true
export function Confetti({ fire }: { fire: boolean }) {
  const pieces = useRef(
    Array.from({ length: COUNT }, (_, i) => ({
      x: new Animated.Value(0),
      y: new Animated.Value(0),
      spin: new Animated.Value(0),
      opacity: new Animated.Value(0),
      fromLeft: i % 2 === 0,
      color: COLORS[i % COLORS.length],
      w: 7 + Math.random() * 6,
      h: 4 + Math.random() * 5,
      distanceX: 120 + Math.random() * 180,
      lift: 160 + Math.random() * 220,
      turns: 2 + Math.random() * 2,
    }))
  ).current;

  useEffect(() => {
    if (!fire) return;
    Animated.parallel(
      pieces.map((p) => {
        const direction = p.fromLeft ? 1 : -1;
        p.opacity.setValue(1);
        p.x.setValue(0);
        p.y.setValue(0);
        p.spin.setValue(0);
        return Animated.parallel([
          Animated.timing(p.x, {
            toValue: direction * p.distanceX,
            duration: 1400,
            easing: Easing.out(Easing.cubic),
            useNativeDriver: true,
          }),
          Animated.sequence([
            Animated.timing(p.y, {
              toValue: -p.lift,
              duration: 700,
              easing: Easing.out(Easing.quad),
              useNativeDriver: true,
            }),
            Animated.timing(p.y, {
              toValue: 260,
              duration: 700,
              easing: Easing.in(Easing.quad),
              useNativeDriver: true,
            }),
          ]),
          Animated.timing(p.spin, { toValue: 1, duration: 1400, useNativeDriver: true }),
          Animated.timing(p.opacity, { toValue: 0, duration: 500, delay: 900, useNativeDriver: true }),
        ]);
      })
    ).start();
  }, [fire]);

  return (
    <View pointerEvents="none" style={StyleSheet.absoluteFill}>
      {pieces.map((p, i) => (
        <Animated.View
          key={i}
          style={{
            position: 'absolute',
            left: p.fromLeft ? 0 : width - p.w,
            top: height * 0.56,
            width: p.w,
            height: p.h,
            borderRadius: 1,
            backgroundColor: p.color,
            opacity: p.opacity,
            transform: [
              { translateX: p.x },
              { translateY: p.y },
              {
                rotate: p.spin.interpolate({
                  inputRange: [0, 1],
                  outputRange: ['0deg', `${p.turns * 360}deg`],
                }),
              },
            ],
          }}
        />
      ))}
    </View>
  );
}
