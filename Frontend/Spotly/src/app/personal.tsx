import { useEffect, useState } from 'react';
import {
  LayoutAnimation,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  UIManager,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { MaterialIcons } from '@expo/vector-icons';
import { useRouter } from 'expo-router';
import { FadeIn } from '../components/FadeIn';
import { HeaderBar, PillButton, TitleRow } from '../components/Chrome';
import { HomeShapes } from '../components/HomeShapes';
import { StateMessage } from '../components/StateMessage';
import { useAuth } from '../context/AuthContext';
import { useRequest } from '../hooks/use-request';
import { type Coupon, getMe, getMyCoupons, logout } from '../lib/api';
import { formatDate } from '../lib/format';
import { goBackOr } from '../lib/navigation';
import { colors, fonts, radius, spacing, text } from '../constants/theme';

// Needed for LayoutAnimation on Android (no effect on newer architectures)
if (Platform.OS === 'android' && UIManager.setLayoutAnimationEnabledExperimental) {
  UIManager.setLayoutAnimationEnabledExperimental(true);
}

export default function PersonalScreen() {
  const router = useRouter();
  const { session, ready } = useAuth();
  const signedIn = session?.accountType === 'user';

  const { data, error, loading, reload } = useRequest(async () => {
    if (!signedIn) return null;
    const [user, coupons] = await Promise.all([getMe(), getMyCoupons()]);
    return { user, coupons };
  }, [signedIn, session?.accountId]);

  // Signed out (or the session expired): back to the sign-in form
  useEffect(() => {
    if (ready && !signedIn) router.replace('/credentials');
  }, [ready, signedIn, router]);

  const signOut = async () => {
    await logout();
    router.replace('/credentials');
  };

  return (
    <SafeAreaView style={styles.screen} edges={['top', 'bottom']}>
      <HeaderBar />
      <TitleRow
        onBack={() => goBackOr(router, '/home')}
        backLabel="Go back to home"
        title="Personal"
        icon="person"
      />

      <HomeShapes position="bottom" height={288} />

      <ScrollView
        contentContainerStyle={styles.body}
        refreshControl={<RefreshControl refreshing={loading && !!data} onRefresh={reload} />}
      >
        {!data ? (
          <StateMessage loading={loading} message={error?.message} onRetry={error ? reload : undefined} />
        ) : (
          <>
            <View style={styles.greeting}>
              <Text style={styles.welcome}>Welcome back</Text>
              <Text style={styles.name}>{data.user.username}</Text>
              <Text style={styles.countText}>
                You have <Text style={styles.countStrong}>{data.user.review_count}</Text>{' '}
                {data.user.review_count === 1 ? 'review' : 'reviews'}
              </Text>
            </View>

            <View style={styles.rewards}>
              <Text style={styles.sectionTitle}>Your coupons</Text>
              {data.coupons.length === 0 ? (
                <View style={styles.rewardCard}>
                  <Text style={styles.rewardSub}>
                    Review spots with a same-day receipt to earn discount coupons. New coupons show up
                    here as soon as you unlock them.
                  </Text>
                </View>
              ) : (
                data.coupons.map((coupon) => <CouponCard key={coupon.code} coupon={coupon} />)
              )}
            </View>
          </>
        )}
      </ScrollView>

      <View style={styles.footer}>
        <PillButton label="Sign out" centered onPress={signOut} />
      </View>
    </SafeAreaView>
  );
}

// Codes are 12 characters; show them in groups of four so they're easy to read out
function formatCode(code: string) {
  return code.match(/.{1,4}/g)?.join('-') ?? code;
}

function CouponCard({ coupon }: { coupon: Coupon }) {
  const [expanded, setExpanded] = useState(false);
  const [revealed, setRevealed] = useState(false);

  const toggle = () => {
    LayoutAnimation.configureNext(LayoutAnimation.Presets.easeInEaseOut);
    setExpanded((value) => !value);
  };

  const where = coupon.allowed_business_ids
    ? 'Valid at selected Spotly spots.'
    : 'Valid at any spot on Spotly.';

  return (
    <View style={styles.rewardCard}>
      <Pressable
        onPress={toggle}
        accessibilityRole="button"
        accessibilityState={{ expanded }}
        style={styles.rewardHeader}
      >
        <View style={styles.rewardText}>
          <Text style={styles.rewardTitle}>{coupon.discount_percent}% off</Text>
          <Text style={styles.rewardSub}>Expires {formatDate(coupon.expires_at)}</Text>
        </View>
        <View style={[styles.badge, styles.badgeOpen]}>
          <MaterialIcons name="redeem" size={20} color={colors.primary} />
        </View>
      </Pressable>

      {expanded && (
        <View style={styles.drawer}>
          <View style={styles.divider} />
          <FadeIn>
            <Text style={styles.drawerText}>
              {coupon.description ? `${coupon.description}. ` : ''}
              {where} Show this code at the till; the spot redeems it once.
            </Text>
          </FadeIn>
          <FadeIn delay={80}>
            {revealed ? (
              <Text style={styles.code} selectable>
                {formatCode(coupon.code)}
              </Text>
            ) : (
              <PillButton label="Show code" onPress={() => setRevealed(true)} />
            )}
          </FadeIn>
        </View>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  screen: {
    flex: 1,
    backgroundColor: colors.surface,
  },
  body: {
    paddingHorizontal: spacing.pageMargin,
    paddingTop: spacing.md,
    paddingBottom: spacing.xl,
    gap: spacing.lg,
  },
  greeting: {
    paddingLeft: spacing.md,
    gap: spacing.xs,
  },
  welcome: {
    ...text.bodyLg,
    color: colors.onSurfaceVariant,
  },
  name: {
    ...text.headline,
    color: colors.primary,
  },
  countText: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
    paddingTop: spacing.xs,
  },
  countStrong: {
    ...text.labelLg,
    color: colors.primary,
  },
  sectionTitle: {
    ...text.title,
    color: colors.primary,
    paddingLeft: spacing.md,
  },
  rewards: {
    gap: spacing.md,
  },
  rewardCard: {
    backgroundColor: colors.surfaceLowest,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.outline,
    padding: spacing.md,
  },
  rewardHeader: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: spacing.md,
  },
  rewardText: {
    flex: 1,
    gap: spacing.xs,
  },
  rewardTitle: {
    ...text.title,
    color: colors.primary,
  },
  rewardSub: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
  },
  badge: {
    width: 40,
    height: 40,
    borderRadius: radius.full,
    borderWidth: 1,
    alignItems: 'center',
    justifyContent: 'center',
  },
  badgeOpen: {
    backgroundColor: colors.mint,
    borderColor: colors.primary,
  },
  drawer: {
    marginTop: spacing.md,
    gap: spacing.sm,
  },
  divider: {
    height: 1,
    backgroundColor: colors.outlineVariant,
    marginBottom: spacing.xs,
  },
  drawerText: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
    marginBottom: spacing.sm,
  },
  code: {
    fontFamily: fonts.mono,
    fontSize: 18,
    lineHeight: 24,
    letterSpacing: 2,
    color: colors.primary,
    textAlign: 'center',
    paddingVertical: spacing.sm,
  },
  footer: {
    paddingHorizontal: spacing.pageMargin,
    paddingTop: spacing.sm,
    paddingBottom: spacing.lg,
  },
});
