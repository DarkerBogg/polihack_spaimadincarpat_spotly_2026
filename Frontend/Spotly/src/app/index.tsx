import { useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { useRouter } from 'expo-router';
import { DiagonalStage } from '../components/DiagonalStage';
import { Logo } from '../components/Logo';
import { colors, fonts } from '../constants/theme';

// How long the splash holds before it exits (matches the design's 2.9s loop)
const SPLASH_HOLD_MS = 2900;

export default function SplashScreen() {
  const router = useRouter();
  const [exiting, setExiting] = useState(false);

  useEffect(() => {
    const timer = setTimeout(() => setExiting(true), SPLASH_HOLD_MS);
    return () => clearTimeout(timer);
  }, []);

  return (
    <DiagonalStage exiting={exiting} onExited={() => router.replace('/home')}>
      <Text style={styles.welcome}>Welcome to</Text>
      <Logo size={32} />
    </DiagonalStage>
  );
}

const styles = StyleSheet.create({
  welcome: {
    fontFamily: fonts.title,
    fontSize: 20,
    lineHeight: 26,
    color: colors.onSurfaceVariant,
    marginBottom: 4,
  },
});
