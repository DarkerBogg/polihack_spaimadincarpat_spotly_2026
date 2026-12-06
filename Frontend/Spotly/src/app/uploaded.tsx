import { useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { Confetti } from '../components/Confetti';
import { DiagonalStage } from '../components/DiagonalStage';
import { colors, fonts, text } from '../constants/theme';

// Shown after a review upload. Returns to the spot details screen.
const AUTO_RETURN_MS = 2800;

export default function UploadedScreen() {
  const router = useRouter();
  const { id = '', coupons = '0' } = useLocalSearchParams<{ id?: string; coupons?: string }>();
  const couponCount = Number(coupons) || 0;
  const [fireConfetti, setFireConfetti] = useState(false);

  useEffect(() => {
    // Give people time to read the coupon line when there is one
    const delay = couponCount > 0 ? AUTO_RETURN_MS + 1200 : AUTO_RETURN_MS;
    const timer = setTimeout(() => {
      router.replace({ pathname: '/details', params: { id } });
    }, delay);
    return () => clearTimeout(timer);
  }, [id, router, couponCount]);

  return (
    <View style={styles.screen}>
      <DiagonalStage finalScale={1.32} onEntered={() => setFireConfetti(true)}>
        <Text style={styles.kicker}>Uploaded</Text>
        <Text style={styles.headline}>Successfully!</Text>
        {couponCount > 0 && (
          <Text style={styles.reward}>
            {couponCount === 1 ? 'You earned a coupon!' : `You earned ${couponCount} coupons!`}
          </Text>
        )}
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
  reward: {
    ...text.labelLg,
    color: colors.mintText,
    textAlign: 'center',
    marginTop: 6,
  },
});
