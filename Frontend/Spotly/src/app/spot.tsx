import { useState } from 'react';
import {
  ActivityIndicator,
  Image,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { MaterialIcons } from '@expo/vector-icons';
import { useRouter } from 'expo-router';
import { HeaderBar, PillButton, TitleRow } from '../components/Chrome';
import { DevLogLink } from '../components/DevLogLink';
import { Field } from '../components/Field';
import { MapAttribution } from '../components/MapAttribution';
import { useLocation } from '../context/LocationContext';
import { useRequest } from '../hooks/use-request';
import {
  claimLocation,
  getBusinessMe,
  type PickedPhoto,
  type PlaceCandidate,
  searchPlaces,
  toApiError,
} from '../lib/api';
import { goBackOr } from '../lib/navigation';
import { pickPhoto } from '../lib/photos';
import { colors, radius, spacing, text } from '../constants/theme';

const PHOTO_HEIGHT = 200;

// Adding a spot: pick the place from the map search (name, address and
// position always come from the map data), then prove ownership with a recent receipt that
// shows the account's legal name.
export default function SpotScreen() {
  const router = useRouter();
  const { coords } = useLocation();
  const { data: account } = useRequest(getBusinessMe, []);

  const [query, setQuery] = useState('');
  const [places, setPlaces] = useState<PlaceCandidate[] | null>(null);
  const [searching, setSearching] = useState(false);
  const [selected, setSelected] = useState<PlaceCandidate | null>(null);
  const [registrationId, setRegistrationId] = useState('');
  const [photo, setPhoto] = useState<PickedPhoto | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const findPlaces = async () => {
    if (query.trim().length < 2) {
      setError('Type the spot name and address, e.g. "Meron, Str. Horea 12, Cluj-Napoca".');
      return;
    }
    setSearching(true);
    setError(null);
    setSelected(null);
    try {
      setPlaces(await searchPlaces(query, coords));
    } catch (e) {
      setError(toApiError(e).message);
    } finally {
      setSearching(false);
    }
  };

  const choosePhoto = async (source: 'camera' | 'library') => {
    const picked = await pickPhoto(source);
    if (picked) {
      setPhoto(picked);
      setError(null);
    }
  };

  const submit = async () => {
    if (!selected) {
      setError('Search for your spot and pick it from the list.');
      return;
    }
    if (!photo) {
      setError('Add a photo of a receipt from this spot (from the last 7 days).');
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await claimLocation({ placeId: selected.place_id, registrationId, receipt: photo });
      router.replace('/submitted');
    } catch (e) {
      setError(toApiError(e).message);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <SafeAreaView style={styles.screen} edges={['top', 'bottom']}>
      <HeaderBar />
      <TitleRow
        onBack={() => goBackOr(router, '/business')}
        backLabel="Go back to business"
        title="Add a spot"
        icon="location-on"
      />

      <KeyboardAvoidingView
        style={styles.flex}
        behavior={Platform.OS === 'ios' ? 'padding' : undefined}
      >
        <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
          <View style={styles.greeting}>
            <Text style={styles.kicker}>Add a spot</Text>
            <Text style={styles.headline}>{account?.receipt_name ?? ' '}</Text>
          </View>

          <Field
            label="Find your spot"
            placeholder="Spot name and address"
            value={query}
            onChangeText={setQuery}
            autoCapitalize="words"
            returnKeyType="search"
            onSubmitEditing={findPlaces}
          />
          <PillButton
            label={searching ? 'Searching the map…' : 'Search the map'}
            icon="search"
            onPress={findPlaces}
            disabled={searching}
          />

          {searching && <ActivityIndicator color={colors.accent} />}
          {places && !searching && (
            <View style={styles.places}>
              {places.length === 0 && (
                <Text style={styles.hint}>
                  No places to eat or drink matched. Try adding the street or city. If your spot is
                  missing from the map, add it at openstreetmap.org and try again in a few days.
                </Text>
              )}
              {places.map((place) => {
                const isSelected = selected?.place_id === place.place_id;
                return (
                  <Pressable
                    key={place.place_id}
                    onPress={() => setSelected(place)}
                    accessibilityRole="radio"
                    accessibilityState={{ selected: isSelected }}
                    style={[styles.placeCard, isSelected && styles.placeCardSelected]}
                  >
                    <MaterialIcons
                      name={isSelected ? 'radio-button-checked' : 'radio-button-unchecked'}
                      size={22}
                      color={colors.primary}
                    />
                    <View style={styles.placeText}>
                      <Text style={styles.placeName}>{place.name}</Text>
                      <Text style={styles.placeAddress}>{place.address}</Text>
                    </View>
                  </Pressable>
                );
              })}
              <MapAttribution />
            </View>
          )}

          <View>
            <Field
              label="Registration ID (optional)"
              placeholder="e.g. RO12345678"
              value={registrationId}
              onChangeText={setRegistrationId}
              autoCapitalize="characters"
              autoCorrect={false}
            />
            <Text style={styles.hint}>
              Your CUI or VAT number. If you add it, it must also be printed on the receipt.
            </Text>
          </View>

          <View style={styles.photoBlock}>
            <Text style={styles.photoLabel}>Proof receipt</Text>
            <Pressable
              onPress={() => choosePhoto('camera')}
              accessibilityRole="button"
              accessibilityLabel="Take a receipt photo"
              style={({ pressed }) => [styles.photoFrame, pressed && styles.pressed]}
            >
              {photo ? (
                <Image source={{ uri: photo.uri }} style={styles.photo} resizeMode="cover" />
              ) : (
                <View style={styles.emptyPhoto}>
                  <MaterialIcons name="receipt-long" size={40} color={colors.primary} />
                  <Text style={styles.emptyTitle}>Take photo</Text>
                  <Text style={styles.emptyHint}>
                    A receipt from this spot from the last 7 days, showing your legal business name
                  </Text>
                </View>
              )}
            </Pressable>
            <Pressable onPress={() => choosePhoto('library')} accessibilityRole="button" hitSlop={6}>
              <Text style={styles.link}>
                {photo ? 'Choose a different photo' : 'Or choose a photo from your gallery'}
              </Text>
            </Pressable>
          </View>

          {error && <Text style={styles.error}>{error}</Text>}

          <PillButton
            label={submitting ? 'Checking your receipt…' : 'Submit spot'}
            icon="add-business"
            onPress={submit}
            disabled={submitting}
          />
          <DevLogLink />
        </ScrollView>
      </KeyboardAvoidingView>
    </SafeAreaView>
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
  body: {
    paddingHorizontal: spacing.pageMargin,
    paddingTop: spacing.md,
    paddingBottom: spacing.xl,
    gap: spacing.md,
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
  places: {
    gap: spacing.sm,
  },
  placeCard: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.md,
    backgroundColor: colors.surfaceLowest,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.outlineVariant,
    padding: spacing.md,
  },
  placeCardSelected: {
    borderColor: colors.primary,
    backgroundColor: colors.mint,
  },
  placeText: {
    flex: 1,
    gap: 2,
  },
  placeName: {
    ...text.labelLg,
    color: colors.primary,
  },
  placeAddress: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
  },
  hint: {
    ...text.labelSm,
    color: colors.onSurfaceVariant,
    paddingLeft: spacing.md,
    paddingTop: spacing.xs,
  },
  photoBlock: {
    gap: spacing.xs,
  },
  photoLabel: {
    ...text.title,
    color: colors.primary,
    paddingLeft: spacing.md,
  },
  photoFrame: {
    height: PHOTO_HEIGHT,
    borderRadius: radius.lg,
    borderWidth: 2,
    borderStyle: 'dashed',
    borderColor: colors.outlineVariant,
    backgroundColor: colors.surfaceLowest,
    overflow: 'hidden',
  },
  photo: {
    width: '100%',
    height: '100%',
  },
  emptyPhoto: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    gap: spacing.xs,
    padding: spacing.md,
  },
  emptyTitle: {
    ...text.bodyLg,
    color: colors.onSurfaceVariant,
  },
  emptyHint: {
    ...text.labelSm,
    color: colors.onSurfaceVariant,
    textAlign: 'center',
  },
  link: {
    ...text.bodyMd,
    color: colors.primary,
    textAlign: 'center',
    textDecorationLine: 'underline',
    paddingTop: spacing.xs,
  },
  error: {
    ...text.bodyMd,
    color: colors.danger,
    textAlign: 'center',
  },
  pressed: {
    opacity: 0.9,
  },
});
