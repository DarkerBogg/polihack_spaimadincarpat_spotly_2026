import { useState } from 'react';
import { ActivityIndicator, Linking, Platform, ScrollView, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { HeaderBar, PillButton, TitleRow } from '../components/Chrome';
import { MapAttribution } from '../components/MapAttribution';
import { SpotImage } from '../components/SpotImage';
import { StateMessage } from '../components/StateMessage';
import { Stars } from '../components/Stars';
import { useAuth } from '../context/AuthContext';
import { useLocation } from '../context/LocationContext';
import { useRequest } from '../hooks/use-request';
import { getLocation, getLocationReviews, type Review, toApiError } from '../lib/api';
import { notify } from '../lib/alert';
import { formatDate, formatReviewCount, mapsUrl } from '../lib/format';
import { goBackOr } from '../lib/navigation';
import { colors, pill, radius, spacing, text } from '../constants/theme';

export default function DetailsScreen() {
  const router = useRouter();
  const { id = '' } = useLocalSearchParams<{ id?: string }>();
  const businessId = Number(id);
  const { city } = useLocation();
  const { session } = useAuth();

  // Always skip HTTP caches here: this page changes right after a review is posted
  const { data, error, loading, reload } = useRequest(async () => {
    const [spot, firstPage] = await Promise.all([
      getLocation(businessId, true),
      getLocationReviews(businessId, undefined, true),
    ]);
    return { spot, firstPage };
  }, [businessId]);

  const [moreReviews, setMoreReviews] = useState<Review[]>([]);
  const [cursor, setCursor] = useState<string | undefined>();
  const [loadingMore, setLoadingMore] = useState(false);
  const nextCursor = cursor ?? data?.firstPage.next_cursor;
  const hasMore = cursor !== '' && !!nextCursor;

  const loadMore = async () => {
    if (!nextCursor) return;
    setLoadingMore(true);
    try {
      const page = await getLocationReviews(businessId, nextCursor);
      setMoreReviews((current) => [...current, ...page.reviews]);
      setCursor(page.next_cursor ?? ''); // '' = no more pages
    } catch (e) {
      notify('Could not load reviews', toApiError(e).message);
    } finally {
      setLoadingMore(false);
    }
  };

  const titleRow = (title: string) => (
    <TitleRow
      onBack={() => goBackOr(router, '/results')}
      backLabel="Go back to results"
      title={title}
      icon="location-on"
    />
  );

  if (!data) {
    return (
      <SafeAreaView style={styles.screen} edges={['top', 'bottom']}>
        <HeaderBar city={city} />
        {titleRow(error?.code === 'location_not_found' ? 'Spot not found' : 'Spot')}
        <View style={styles.body}>
          {error ? (
            <StateMessage
              message={error.message}
              onRetry={error.code === 'location_not_found' ? undefined : reload}
            />
          ) : (
            <StateMessage loading={loading} />
          )}
        </View>
      </SafeAreaView>
    );
  }

  const { spot, firstPage } = data;
  const reviews = [...firstPage.reviews, ...moreReviews];
  const typicalSpend = spot.prices
    .filter((price) => price.priced_reviews > 0)
    .map((price) => `${price.average_paid} ${price.currency}`)
    .join(' · ');

  const openMaps = () => {
    Linking.openURL(mapsUrl(spot.name, spot.lat, spot.lng, Platform.OS));
  };

  const leaveReview = () => {
    if (session?.accountType === 'business') {
      notify('Personal account needed', 'Business accounts cannot post reviews. Sign in with a personal account.');
      return;
    }
    if (!session) {
      router.push({ pathname: '/credentials', params: { reason: 'review' } });
      return;
    }
    router.push({ pathname: '/review', params: { id: String(spot.business_id), name: spot.name } });
  };

  return (
    <SafeAreaView style={styles.screen} edges={['top', 'bottom']}>
      <HeaderBar city={city} />
      {titleRow(spot.name)}

      <ScrollView contentContainerStyle={styles.body}>
        <View style={styles.infoCard}>
          <SpotImage uri={null} style={styles.cover} />
          {(spot.address || spot.city) && (
            <Text style={styles.address}>{spot.address || spot.city}</Text>
          )}
        </View>

        <PillButton label="See location" icon="location-on" trailingIcon="open-in-new" onPress={openMaps} />

        <PillButton label="Leave a review" icon="edit-note" onPress={leaveReview} />

        <View style={[pill.base, styles.ratingPill]}>
          <Text style={styles.ratingLabel}>Rating</Text>
          <View style={styles.ratingValueRow}>
            <Stars rating={spot.average_stars ?? 0} size={16} />
            <Text style={styles.ratingValue}>
              {spot.average_stars !== null ? spot.average_stars.toFixed(1) : 'New'}
            </Text>
          </View>
        </View>

        {typicalSpend ? (
          <View style={[pill.base, styles.ratingPill]}>
            <Text style={styles.ratingLabel}>Typical spend</Text>
            <Text style={styles.ratingValue}>{typicalSpend}</Text>
          </View>
        ) : null}

        <Text style={styles.reviewsHeading}>{formatReviewCount(spot.review_count)}</Text>

        <View style={styles.reviews}>
          {reviews.length === 0 && (
            <Text style={styles.emptyReviews}>
              Be the first to review {spot.name}. Every review is backed by a same-day receipt.
            </Text>
          )}
          {reviews.map((review) => (
            <ReviewCard key={review.review_id} review={review} />
          ))}
          {hasMore &&
            (loadingMore ? (
              <ActivityIndicator color={colors.accent} />
            ) : (
              <PillButton label="Show more reviews" icon="expand-more" onPress={loadMore} centered />
            ))}
        </View>

        <MapAttribution />
      </ScrollView>
    </SafeAreaView>
  );
}

function ReviewCard({ review }: { review: Review }) {
  return (
    <View style={styles.reviewCard}>
      <View style={styles.reviewHeader}>
        <Text style={styles.reviewAuthor}>{review.author}</Text>
        <View style={styles.ratingValueRow}>
          <Stars rating={review.stars} size={14} />
          <Text style={styles.reviewScore}>{review.stars}</Text>
        </View>
      </View>
      <Text style={styles.reviewText}>{review.text}</Text>
      <Text style={styles.reviewMeta}>
        {formatDate(review.post_date)}
        {review.total_amount && review.currency ? ` · Paid ${review.total_amount} ${review.currency}` : ''}
        {' · Verified receipt'}
      </Text>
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
    paddingTop: spacing.sm,
    paddingBottom: spacing.lg,
    gap: spacing.md,
  },
  infoCard: {
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.outlineVariant,
    backgroundColor: colors.surfaceLowest,
    overflow: 'hidden',
  },
  cover: {
    width: '100%',
    height: 140,
  },
  address: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
    padding: spacing.md,
  },
  ratingPill: {
    justifyContent: 'space-between',
  },
  ratingLabel: {
    ...text.bodyLg,
    color: colors.onSurfaceVariant,
  },
  ratingValueRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.xs,
  },
  ratingValue: {
    ...text.labelLg,
    color: colors.primary,
    paddingLeft: spacing.xs,
  },
  reviewsHeading: {
    ...text.title,
    color: colors.primary,
    paddingLeft: spacing.md,
  },
  reviews: {
    gap: spacing.md,
  },
  emptyReviews: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
    textAlign: 'center',
    paddingVertical: spacing.md,
  },
  reviewCard: {
    backgroundColor: colors.surfaceLowest,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.outlineVariant,
    padding: spacing.md,
    gap: spacing.xs,
  },
  reviewHeader: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: spacing.sm,
  },
  reviewAuthor: {
    ...text.labelLg,
    color: colors.primary,
    flexShrink: 1,
  },
  reviewScore: {
    ...text.labelSm,
    color: colors.onSurface,
    paddingLeft: spacing.xs,
  },
  reviewText: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
  },
  reviewMeta: {
    ...text.labelSm,
    color: colors.outline,
    paddingTop: spacing.xs,
  },
});
