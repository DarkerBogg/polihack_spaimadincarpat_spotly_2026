import { useState } from 'react';
import {
  Image,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { MaterialIcons } from '@expo/vector-icons';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { HeaderBar, PillButton, TitleRow } from '../components/Chrome';
import { DevLogLink } from '../components/DevLogLink';
import { Stars } from '../components/Stars';
import { useAuth } from '../context/AuthContext';
import { useLocation } from '../context/LocationContext';
import { createReview, type PickedPhoto, toApiError } from '../lib/api';
import { notify } from '../lib/alert';
import { goBackOr } from '../lib/navigation';
import { pickPhoto } from '../lib/photos';
import { colors, pill, radius, spacing, text } from '../constants/theme';

// Same limits as the backend (reviews must be 40-5000 characters)
const MIN_REVIEW_LENGTH = 40;
const MAX_REVIEW_LENGTH = 5000;

export default function ReviewScreen() {
  const router = useRouter();
  const { id = '', name = '' } = useLocalSearchParams<{ id?: string; name?: string }>();
  const { city } = useLocation();
  const [rating, setRating] = useState(5);
  const [reviewText, setReviewText] = useState('');
  const { session } = useAuth();
  const [photo, setPhoto] = useState<PickedPhoto | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const trimmedLength = reviewText.trim().length;
  const charactersMissing = Math.max(0, MIN_REVIEW_LENGTH - trimmedLength);

  const choosePhoto = async (source: 'camera' | 'library') => {
    const picked = await pickPhoto(source);
    if (picked) {
      setPhoto(picked);
      setError(null);
    }
  };

  const upload = async () => {
    if (!session) {
      router.push({ pathname: '/credentials', params: { reason: 'review' } });
      return;
    }
    if (charactersMissing > 0) {
      setError(`Write at least ${MIN_REVIEW_LENGTH} characters (${charactersMissing} more).`);
      return;
    }
    if (!photo) {
      setError("Take a photo of today's receipt from this spot.");
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const result = await createReview({
        businessId: Number(id),
        stars: rating,
        text: reviewText.trim(),
        receipt: photo,
      });
      router.replace({
        pathname: '/uploaded',
        params: { id, coupons: String(result.coupons_awarded.length) },
      });
    } catch (e) {
      const apiError = toApiError(e);
      if (apiError.code === 'session_expired' || apiError.code === 'login_required') {
        notify('Please sign in again', apiError.message);
        router.push({ pathname: '/credentials', params: { reason: 'review' } });
        return;
      }
      setError(apiError.message);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <SafeAreaView style={styles.screen} edges={['top', 'bottom']}>
      <HeaderBar city={city} />

      <TitleRow
        onBack={() => goBackOr(router, '/home')}
        backLabel="Go back to spot details"
        title="Add a review"
        icon="rate-review"
      />

      <KeyboardAvoidingView
        style={styles.flex}
        behavior={Platform.OS === 'ios' ? 'padding' : undefined}
      >
        <ScrollView
          contentContainerStyle={styles.body}
          keyboardShouldPersistTaps="handled"
        >
          <View style={[pill.base, styles.locationPill]}>
            <Text style={styles.locationName}>{name}</Text>
            <MaterialIcons name="location-on" size={24} color={colors.primary} />
          </View>

          <View style={[pill.base, styles.ratingPill]}>
            <Text style={styles.label}>Rating</Text>
            <View style={styles.ratingRight}>
              <Stars rating={rating} size={24} onChange={setRating} />
              <Text style={styles.ratingValue}>{rating}</Text>
            </View>
          </View>

          <View style={styles.card}>
            <View style={styles.cardHeader}>
              <Text style={styles.label}>Review</Text>
              <Text style={styles.counter}>
                {charactersMissing > 0
                  ? `${charactersMissing} more to go`
                  : `${reviewText.length}/${MAX_REVIEW_LENGTH}`}
              </Text>
            </View>
            <TextInput
              value={reviewText}
              onChangeText={setReviewText}
              maxLength={MAX_REVIEW_LENGTH}
              multiline
              textAlignVertical="top"
              placeholder="Share what you liked about this spot..."
              placeholderTextColor={colors.onSurfaceVariant}
              style={styles.textArea}
            />
          </View>

          <Pressable
            onPress={() => choosePhoto('camera')}
            accessibilityRole="button"
            accessibilityLabel="Take a receipt photo"
            style={({ pressed }) => [styles.photoCard, pressed && styles.pressed]}
          >
            <View style={styles.photoFrame}>
              {photo ? (
                <Image source={{ uri: photo.uri }} style={styles.photo} resizeMode="cover" />
              ) : (
                <View style={styles.photoPlaceholder}>
                  <MaterialIcons name="photo-camera" size={40} color={colors.primary} />
                  <Text style={styles.placeholderTitle}>Take photo</Text>
                  <Text style={styles.placeholderHint}>
                    Today&apos;s receipt from this spot, flat and in focus
                  </Text>
                </View>
              )}
            </View>
          </Pressable>

          <Pressable onPress={() => choosePhoto('library')} accessibilityRole="button" hitSlop={6}>
            <Text style={styles.link}>{photo ? 'Choose a different photo' : 'Or choose a photo from your gallery'}</Text>
          </Pressable>

          {error && <Text style={styles.error}>{error}</Text>}

          <PillButton
            label={submitting ? 'Checking your receipt…' : 'Upload review'}
            icon="edit-note"
            onPress={upload}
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
    paddingTop: spacing.sm,
    paddingBottom: spacing.lg,
    gap: spacing.md,
  },
  locationPill: {
    backgroundColor: colors.surfaceLow,
    justifyContent: 'space-between',
  },
  locationName: {
    ...text.bodyLg,
    color: colors.onSurface,
    flex: 1,
  },
  ratingPill: {
    justifyContent: 'space-between',
  },
  label: {
    ...text.bodyLg,
    color: colors.onSurfaceVariant,
  },
  ratingRight: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.xs,
  },
  ratingValue: {
    ...text.labelLg,
    color: colors.primary,
    paddingLeft: spacing.xs,
  },
  card: {
    backgroundColor: colors.surfaceLowest,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.outlineVariant,
    padding: spacing.md,
    gap: spacing.sm,
  },
  cardHeader: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  counter: {
    ...text.labelSm,
    color: colors.onSurfaceVariant,
  },
  textArea: {
    minHeight: 96,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.outline,
    backgroundColor: colors.surfaceLowest,
    padding: spacing.md,
    ...text.bodyMd,
    color: colors.onSurface,
  },
  photoCard: {
    minHeight: 240,
    backgroundColor: colors.surfaceLowest,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.outlineVariant,
    padding: spacing.md,
  },
  photoFrame: {
    flex: 1,
    minHeight: 208,
    borderRadius: radius.lg,
    borderWidth: 2,
    borderStyle: 'dashed',
    borderColor: colors.outlineVariant,
    overflow: 'hidden',
  },
  photo: {
    width: '100%',
    height: '100%',
    minHeight: 208,
  },
  photoPlaceholder: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    gap: spacing.xs,
    padding: spacing.md,
  },
  placeholderTitle: {
    ...text.bodyLg,
    color: colors.onSurfaceVariant,
  },
  placeholderHint: {
    ...text.labelSm,
    color: colors.onSurfaceVariant,
  },
  link: {
    ...text.bodyMd,
    color: colors.primary,
    textAlign: 'center',
    textDecorationLine: 'underline',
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
