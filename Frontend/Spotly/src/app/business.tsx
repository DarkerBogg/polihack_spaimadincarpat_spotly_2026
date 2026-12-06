import { useCallback, useEffect, useState } from 'react';
import {
  ActivityIndicator,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { MaterialIcons } from '@expo/vector-icons';
import { useFocusEffect, useRouter } from 'expo-router';
import { HeaderBar, PillButton, TitleRow } from '../components/Chrome';
import { Field } from '../components/Field';
import { SpotImage } from '../components/SpotImage';
import { StateMessage } from '../components/StateMessage';
import { Stars } from '../components/Stars';
import { useAuth } from '../context/AuthContext';
import { useRequest } from '../hooks/use-request';
import {
  getBusinessMe,
  getOwnedLocations,
  logout,
  type OwnedLocation,
  redeemCoupon,
  removeLocation,
  toApiError,
} from '../lib/api';
import { confirmAction, notify } from '../lib/alert';
import { formatDate, formatReviewCount } from '../lib/format';
import { goBackOr } from '../lib/navigation';
import { colors, pill, radius, spacing, text } from '../constants/theme';

export default function BusinessScreen() {
  const router = useRouter();
  const { session, ready } = useAuth();
  const signedIn = session?.accountType === 'business';
  const [removingId, setRemovingId] = useState<number | null>(null);

  const { data, error, loading, reload } = useRequest(async () => {
    if (!signedIn) return null;
    const [account, locations] = await Promise.all([getBusinessMe(), getOwnedLocations()]);
    return { account, locations };
  }, [signedIn, session?.accountId]);

  // Reload when coming back from "Add a spot"
  const [focusCount, setFocusCount] = useState(0);
  useFocusEffect(
    useCallback(() => {
      setFocusCount((n) => n + 1);
    }, [])
  );
  useEffect(() => {
    if (focusCount > 1) reload();
  }, [focusCount, reload]);

  useEffect(() => {
    if (ready && !signedIn) router.replace('/credentials');
  }, [ready, signedIn, router]);

  const remove = async (listing: OwnedLocation) => {
    const ok = await confirmAction(
      'Remove this spot?',
      `${listing.name} will be removed from your account. Its reviews stay on Spotly.`,
      'Remove'
    );
    if (!ok) return;
    setRemovingId(listing.business_id);
    try {
      await removeLocation(listing.business_id);
      reload();
    } catch (e) {
      notify('Could not remove the spot', toApiError(e).message);
    } finally {
      setRemovingId(null);
    }
  };

  const signOut = async () => {
    await logout();
    router.replace('/credentials');
  };

  const liveLocations = data?.locations.filter((location) => location.visible) ?? [];

  return (
    <SafeAreaView style={styles.screen} edges={['top', 'bottom']}>
      <HeaderBar />
      <TitleRow
        onBack={() => goBackOr(router, '/home')}
        backLabel="Go back to home"
        title="Business"
        icon="storefront"
      />

      <ScrollView
        contentContainerStyle={styles.body}
        keyboardShouldPersistTaps="handled"
        refreshControl={<RefreshControl refreshing={loading && !!data} onRefresh={reload} />}
      >
        {!data ? (
          <StateMessage loading={loading} message={error?.message} onRetry={error ? reload : undefined} />
        ) : (
          <>
            <View style={styles.greeting}>
              <Text style={styles.kicker}>Dashboard</Text>
              <Text style={styles.headline}>{data.account.receipt_name}</Text>
            </View>

            <PillButton label="Add another spot" icon="add-business" onPress={() => router.push('/spot')} />

            {liveLocations.length > 0 && <RedeemCard locations={liveLocations} />}

            <View style={styles.listings}>
              {data.locations.length === 0 && (
                <Text style={styles.empty}>
                  You have no spots yet. Add one with a recent receipt that shows your legal business name.
                </Text>
              )}
              {data.locations.map((listing) => (
                <View key={listing.business_id} style={styles.listingCard}>
                  <View style={styles.listingRow}>
                    <SpotImage uri={null} style={styles.thumb} />
                    <View style={styles.listingText}>
                      <Text style={styles.listingName} numberOfLines={1}>
                        {listing.name}
                      </Text>
                      <Text style={styles.listingAddress} numberOfLines={1}>
                        {listing.address || listing.city}
                      </Text>
                      <View style={styles.ratingRow}>
                        <Stars rating={listing.average_stars ?? 0} size={16} />
                        <Text style={styles.ratingValue}>
                          {listing.average_stars !== null
                            ? listing.average_stars.toFixed(1)
                            : formatReviewCount(0)}
                        </Text>
                      </View>
                    </View>
                  </View>

                  <View style={[styles.status, listing.visible ? styles.statusLive : styles.statusPending]}>
                    <MaterialIcons
                      name={listing.visible ? 'check-circle' : 'schedule'}
                      size={16}
                      color={listing.visible ? colors.mintText : colors.onSurfaceVariant}
                    />
                    <Text style={styles.statusText}>
                      {listing.visible && listing.partner_until
                        ? `Live on Spotly until ${formatDate(listing.partner_until)}`
                        : 'Not live yet: waiting for partnership activation'}
                    </Text>
                  </View>

                  <Pressable
                    onPress={() => remove(listing)}
                    disabled={removingId === listing.business_id}
                    accessibilityRole="button"
                    style={({ pressed }) => [styles.removeButton, pressed && styles.pressed]}
                  >
                    {removingId === listing.business_id ? (
                      <ActivityIndicator color={colors.white} />
                    ) : (
                      <>
                        <MaterialIcons name="delete" size={20} color={colors.white} />
                        <Text style={styles.removeLabel}>Remove this spot</Text>
                      </>
                    )}
                  </Pressable>
                </View>
              ))}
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

// Redeems a customer's coupon code at one of the business's live spots
function RedeemCard({ locations }: { locations: OwnedLocation[] }) {
  const [code, setCode] = useState('');
  const [selectedId, setSelectedId] = useState(locations[0].business_id);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ ok: boolean; message: string } | null>(null);

  // Keep the selection valid if the list changes
  const businessId = locations.some((l) => l.business_id === selectedId)
    ? selectedId
    : locations[0].business_id;

  const redeem = async () => {
    if (!code.trim()) {
      setResult({ ok: false, message: 'Enter the code the customer shows you.' });
      return;
    }
    setBusy(true);
    setResult(null);
    try {
      const coupon = await redeemCoupon(code, businessId);
      setResult({ ok: true, message: `Redeemed: ${coupon.discount_percent}% off. ${coupon.description}` });
      setCode('');
    } catch (e) {
      setResult({ ok: false, message: toApiError(e).message });
    } finally {
      setBusy(false);
    }
  };

  return (
    <View style={styles.redeemCard}>
      <Field
        label="Redeem a coupon"
        placeholder="e.g. ABCD-EFGH-JKMN"
        value={code}
        onChangeText={setCode}
        autoCapitalize="characters"
        autoCorrect={false}
        onSubmitEditing={redeem}
      />
      {locations.length > 1 && (
        <View style={styles.chips}>
          {locations.map((location) => (
            <Pressable
              key={location.business_id}
              onPress={() => setSelectedId(location.business_id)}
              accessibilityRole="button"
              accessibilityState={{ selected: location.business_id === businessId }}
              style={[styles.chip, location.business_id === businessId && styles.chipSelected]}
            >
              <Text style={styles.chipText} numberOfLines={1}>
                {location.name}
              </Text>
            </Pressable>
          ))}
        </View>
      )}
      {result && <Text style={result.ok ? styles.success : styles.error}>{result.message}</Text>}
      <PillButton label={busy ? 'Checking…' : 'Redeem'} icon="redeem" onPress={redeem} disabled={busy} />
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
  kicker: {
    ...text.bodyLg,
    color: colors.onSurfaceVariant,
  },
  headline: {
    ...text.headline,
    color: colors.primary,
  },
  empty: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
    textAlign: 'center',
  },
  listings: {
    gap: spacing.md,
  },
  listingCard: {
    backgroundColor: colors.surfaceLowest,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.outline,
    padding: spacing.md,
    gap: spacing.md,
  },
  listingRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.md,
  },
  thumb: {
    width: 80,
    height: 80,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.outlineVariant,
  },
  listingText: {
    flex: 1,
    minWidth: 0,
    gap: spacing.xs,
  },
  listingName: {
    ...text.title,
    color: colors.primary,
  },
  listingAddress: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
  },
  ratingRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.xs,
  },
  ratingValue: {
    ...text.labelSm,
    color: colors.primary,
    paddingLeft: spacing.xs,
  },
  status: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.sm,
    borderRadius: radius.full,
    paddingHorizontal: spacing.md,
    paddingVertical: spacing.xs,
  },
  statusLive: {
    backgroundColor: colors.mint,
  },
  statusPending: {
    backgroundColor: colors.surfaceLow,
  },
  statusText: {
    ...text.labelSm,
    color: colors.primary,
    flexShrink: 1,
  },
  removeButton: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: spacing.sm,
    backgroundColor: colors.danger,
    borderRadius: radius.full,
    paddingVertical: 12,
    minHeight: 46,
  },
  removeLabel: {
    ...text.labelLg,
    color: colors.white,
  },
  redeemCard: {
    backgroundColor: colors.surfaceLowest,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.outline,
    padding: spacing.md,
    gap: spacing.sm,
  },
  chips: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    gap: spacing.sm,
  },
  chip: {
    ...pill.base,
    paddingHorizontal: spacing.md,
    paddingVertical: spacing.xs,
    maxWidth: '100%',
  },
  chipSelected: {
    backgroundColor: colors.mint,
    borderColor: colors.primary,
  },
  chipText: {
    ...text.labelLg,
    color: colors.primary,
  },
  success: {
    ...text.bodyMd,
    color: colors.mintText,
  },
  error: {
    ...text.bodyMd,
    color: colors.danger,
  },
  footer: {
    paddingHorizontal: spacing.pageMargin,
    paddingTop: spacing.sm,
    paddingBottom: spacing.lg,
  },
  pressed: {
    opacity: 0.85,
  },
});
