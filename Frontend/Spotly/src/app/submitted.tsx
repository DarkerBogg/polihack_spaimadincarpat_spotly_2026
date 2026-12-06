import { useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { useRouter } from 'expo-router';
import { Confetti } from '../components/Confetti';
import { DiagonalStage } from '../components/DiagonalStage';
import { colors, fonts, text } from '../constants/theme';

// Shown after a new spot is submitted. Returns to the business dashboard.
const AUTO_RETURN_MS = 2800;

export default function SubmittedScreen() {
  const router = useRouter();
  const [fireConfetti, setFireConfetti] = useState(false);

  useEffect(() => {
    const timer = setTimeout(() => router.replace('/business'), AUTO_RETURN_MS);
    return () => clearTimeout(timer);
  }, [router]);

  return (
    <View style={styles.screen}>
      <DiagonalStage finalScale={1.32} onEntered={() => setFireConfetti(true)}>
        <Text style={styles.kicker}>Submitted</Text>
        <Text style={styles.headline}>Successfully!</Text>
      </DiagonalStage>
      <Confetti fire={fireConfetti} />
    </View>
  );
}

const styles = StyleSheet.create({
  screen: {
    flex: 1,
    backgroundColor: colors.surface,
  },
  kicker: {
    fontFamily: fonts.body,
    fontSize: 20,
    lineHeight: 26,
    color: colors.primary,
  },
  headline: {
    ...text.display,
    color: colors.primary,
    textAlign: 'center',
  },
});
