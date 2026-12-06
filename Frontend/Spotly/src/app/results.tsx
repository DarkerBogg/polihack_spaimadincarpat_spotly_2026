import { type ReactNode, useEffect, useState } from 'react';
import { FlatList, Pressable, StyleSheet, Text, TextInput, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { MaterialIcons } from '@expo/vector-icons';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { HeaderBar, TitleRow } from '../components/Chrome';
import { MapAttribution } from '../components/MapAttribution';
import { SpotImage } from '../components/SpotImage';
import { StateMessage } from '../components/StateMessage';
import { Stars } from '../components/Stars';
import { useLocation } from '../context/LocationContext';
import { useRequest } from '../hooks/use-request';
import { type LocationSummary, searchLocations } from '../lib/api';
import { formatDistance, formatReviewCount } from '../lib/format';
import { goBackOr } from '../lib/navigation';
import { colors, radius, spacing, text } from '../constants/theme';

// Wait for a pause in typing before asking the server
const SEARCH_DEBOUNCE_MS = 350;

export default function ResultsScreen() {
  const router = useRouter();
  const { q = '' } = useLocalSearchParams<{ q?: string }>();
  const { city, searchArea } = useLocation();
  const [query, setQuery] = useState(q);
  const [debouncedQuery, setDebouncedQuery] = useState(q);

  useEffect(() => {
    const timer = setTimeout(() => setDebouncedQuery(query.trim()), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [query]);

  const areaKey = JSON.stringify(searchArea);
  const { data, error, loading, reload } = useRequest(
    () => (searchArea ? searchLocations(searchArea, debouncedQuery) : Promise.resolve([])),
    [areaKey, debouncedQuery]
  );
  const results = data ?? [];

  let emptyState: ReactNode = null;
  if (!searchArea) {
    emptyState = <StateMessage message="Choose a location on the home screen first." />;
  } else if (error) {
    emptyState = <StateMessage message={error.message} onRetry={reload} />;
  } else if (loading) {
    emptyState = <StateMessage loading />;
  } else {
    emptyState = (
      <StateMessage
        message={
          debouncedQuery
            ? `No spots match "${debouncedQuery}" in ${city || 'this area'}.`
            : `No Spotly partners in ${city || 'this area'} yet.`
        }
      />
    );
  }

  return (
    <SafeAreaView style={styles.screen} edges={['top', 'bottom']}>
      <HeaderBar city={city} />

      <TitleRow onBack={() => goBackOr(router, '/home')} backLabel="Go back to search">
        <TextInput
          value={query}
          onChangeText={setQuery}
          placeholder="Search spots"
          placeholderTextColor={colors.onSurfaceVariant}
          returnKeyType="search"
          onSubmitEditing={() => setDebouncedQuery(query.trim())}
          style={styles.searchInput}
          accessibilityLabel="Search spots"
        />
        <MaterialIcons name="search" size={24} color={colors.primary} />
      </TitleRow>

      <FlatList
        style={styles.flex}
        data={error ? [] : results}
        keyExtractor={(spot) => String(spot.business_id)}
        contentContainerStyle={styles.list}
        refreshing={loading && results.length > 0}
        onRefresh={reload}
        renderItem={({ item }) => (
          <SpotCard
            spot={item}
            onPress={() =>
              router.push({ pathname: '/details', params: { id: String(item.business_id) } })
            }
          />
        )}
        ListEmptyComponent={emptyState}
        ListFooterComponent={results.length > 0 && !error ? <MapAttribution /> : null}
      />
    </SafeAreaView>
  );
}

function SpotCard({ spot, onPress }: { spot: LocationSummary; onPress: () => void }) {
  const where =
    spot.distance_meters !== undefined ? formatDistance(spot.distance_meters) : spot.address || spot.city;

  return (
    <Pressable
      onPress={onPress}
      accessibilityRole="button"
      style={({ pressed }) => [styles.card, pressed && styles.pressed]}
    >
      <SpotImage uri={null} style={styles.cover} />
      <View style={styles.cardBody}>
        <View style={styles.titleRow}>
          <Text style={styles.cardTitle} numberOfLines={1}>
            {spot.name}
          </Text>
          {spot.promoted && <Text style={styles.badge}>Top rated</Text>}
        </View>
        <View style={styles.ratingRow}>
          <Stars rating={spot.average_stars ?? 0} size={16} />
          <Text style={styles.ratingValue}>
            {spot.average_stars !== null ? spot.average_stars.toFixed(1) : 'New'}
          </Text>
        </View>
        <View style={styles.cardFooter}>
          <Text style={styles.distance} numberOfLines={1}>
            {where}
          </Text>
          <Text style={styles.reviewCount}>{formatReviewCount(spot.review_count)}</Text>
        </View>
      </View>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  screen: {
    flex: 1,
    backgroundColor: colors.surface,
  },
  flex: {
    flex: 1,
  },
  searchInput: {
    flex: 1,
    ...text.bodyLg,
    color: colors.onSurface,
    paddingVertical: 0,
  },
  list: {
    paddingHorizontal: spacing.pageMargin,
    paddingVertical: spacing.sm,
    paddingBottom: spacing.lg,
    gap: spacing.md,
  },
  card: {
    backgroundColor: colors.surfaceLowest,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.outlineVariant,
    overflow: 'hidden',
  },
  cover: {
    width: '100%',
    height: 120,
  },
  cardBody: {
    padding: spacing.md,
    gap: spacing.sm,
  },
  titleRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.sm,
  },
  cardTitle: {
    ...text.title,
    color: colors.primary,
    flexShrink: 1,
  },
  badge: {
    ...text.labelSm,
    color: colors.mintText,
    backgroundColor: colors.mint,
    borderRadius: radius.full,
    paddingHorizontal: spacing.sm,
    paddingVertical: 2,
    overflow: 'hidden',
  },
  ratingRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.xs,
  },
  ratingValue: {
    ...text.labelLg,
    color: colors.onSurface,
    paddingLeft: spacing.xs,
  },
  cardFooter: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    gap: spacing.md,
    borderTopWidth: 1,
    borderTopColor: colors.outlineVariant,
    paddingTop: spacing.sm,
  },
  distance: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
    flexShrink: 1,
  },
  reviewCount: {
    ...text.labelLg,
    color: colors.secondary,
  },
  pressed: {
    opacity: 0.9,
  },
});
