import { useState } from 'react';
import {
  ActivityIndicator,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { MaterialIcons } from '@expo/vector-icons';
import * as Location from 'expo-location';
import { useRouter } from 'expo-router';
import { HomeShapes } from '../components/HomeShapes';
import { Logo } from '../components/Logo';
import { useAuth } from '../context/AuthContext';
import { useLocation } from '../context/LocationContext';
import { notify } from '../lib/alert';
import { colors, pill, radius, spacing, text } from '../constants/theme';

export default function HomeScreen() {
  const router = useRouter();
  const { session } = useAuth();
  const { city, coords, setCity, setDetected, searchArea } = useLocation();
  const [query, setQuery] = useState('');
  const [detecting, setDetecting] = useState(false);

  // Signed-in accounts go straight to their dashboard
  const openAccount = () => {
    if (session?.accountType === 'user') router.push('/personal');
    else if (session?.accountType === 'business') router.push('/business');
    else router.push('/credentials');
  };

  const detectLocation = async () => {
    setDetecting(true);
    try {
      const { status } = await Location.requestForegroundPermissionsAsync();
      if (status !== 'granted') {
        notify('Location is off', 'Allow location access, or type your city instead.');
        return;
      }
      const position = await Location.getCurrentPositionAsync({
        accuracy: Location.Accuracy.Balanced,
      });
      const here = { lat: position.coords.latitude, lng: position.coords.longitude };
      // The name is only for display; the search uses the coordinates.
      let name = 'Near me';
      try {
        const [place] = await Location.reverseGeocodeAsync(position.coords);
        name = place?.city ?? place?.subregion ?? place?.region ?? name;
      } catch {
        // Reverse geocoding is not available everywhere (e.g. some web browsers)
      }
      setDetected(name, here);
    } catch {
      notify('Location unavailable', 'Could not read your location. Type your city instead.');
    } finally {
      setDetecting(false);
    }
  };

  const search = () => {
    if (!searchArea) {
      notify('Choose a location', 'Type your city, or tap the pin to use your current location.');
      return;
    }
    router.push({ pathname: '/results', params: { q: query.trim() } });
  };

  return (
    <SafeAreaView style={styles.screen} edges={['top', 'bottom']}>
      <HomeShapes position="top" />
      <HomeShapes position="bottom" />

      <KeyboardAvoidingView
        style={styles.flex}
        behavior={Platform.OS === 'ios' ? 'padding' : undefined}
      >
        <View style={styles.topBar}>
          <Logo size={32} />
          <View style={styles.topActions}>
            {__DEV__ && (
              <Pressable
                onPress={() => router.push('/logs')}
                accessibilityRole="button"
                accessibilityLabel="Dev log"
                style={({ pressed }) => [styles.accountButton, pressed && styles.pressed]}
              >
                <MaterialIcons name="bug-report" size={22} color={colors.onSurfaceVariant} />
              </Pressable>
            )}
            <Pressable
              onPress={openAccount}
              accessibilityRole="button"
              accessibilityLabel="Account"
              style={({ pressed }) => [styles.accountButton, pressed && styles.pressed]}
            >
              <MaterialIcons name="person" size={24} color={colors.primary} />
            </Pressable>
          </View>
        </View>

        <View style={styles.content}>
          <View style={styles.heading}>
            <Text style={styles.headline}>Find a spot</Text>
            <Text style={styles.subtitle}>Where do you want to eat</Text>
          </View>

          <View style={styles.form}>
            <View style={styles.row}>
              <View style={[pill.base, styles.locationPill]}>
                <TextInput
                  value={city}
                  onChangeText={setCity}
                  placeholder="Choose your location"
                  placeholderTextColor={colors.onSurfaceVariant}
                  style={styles.input}
                  accessibilityLabel="Choose your location"
                />
              </View>
              <Pressable
                onPress={detectLocation}
                disabled={detecting}
                accessibilityRole="button"
                accessibilityLabel="Use current location"
                style={({ pressed }) => [styles.detectButton, (pressed || detecting) && styles.pressed]}
              >
                {detecting ? (
                  <ActivityIndicator color={colors.primary} />
                ) : (
                  <MaterialIcons name={coords ? 'my-location' : 'location-on'} size={24} color={colors.primary} />
                )}
              </Pressable>
            </View>

            <View style={pill.base}>
              <TextInput
                value={query}
                onChangeText={setQuery}
                placeholder="Search spots"
                placeholderTextColor={colors.onSurfaceVariant}
                style={styles.input}
                returnKeyType="search"
                onSubmitEditing={search}
                accessibilityLabel="Search spots"
              />
              <Pressable onPress={search} hitSlop={8} accessibilityRole="button" accessibilityLabel="Search">
                <MaterialIcons name="search" size={24} color={colors.primary} />
              </Pressable>
            </View>
          </View>
        </View>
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
  topBar: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: spacing.pageMargin,
    paddingTop: spacing.md,
  },
  topActions: {
    flexDirection: 'row',
    gap: spacing.sm,
  },
  accountButton: {
    width: 44,
    height: 44,
    borderRadius: radius.full,
    backgroundColor: colors.surfaceLowest,
    alignItems: 'center',
    justifyContent: 'center',
    shadowColor: colors.brandInk,
    shadowOpacity: 0.18,
    shadowRadius: 12,
    shadowOffset: { width: 0, height: 6 },
    elevation: 4,
  },
  content: {
    flex: 1,
    justifyContent: 'center',
    paddingHorizontal: spacing.pageMargin,
    gap: spacing.md,
  },
  heading: {
    paddingLeft: spacing.md,
    gap: spacing.xs,
  },
  headline: {
    ...text.headline,
    color: colors.primary,
  },
  subtitle: {
    ...text.bodyLg,
    color: colors.onSurfaceVariant,
  },
  form: {
    gap: spacing.md,
  },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.sm,
  },
  locationPill: {
    flex: 1,
  },
  detectButton: {
    height: 42,
    width: 56,
    borderRadius: radius.full,
    borderWidth: 1,
    borderColor: colors.primary,
    backgroundColor: colors.mint,
    alignItems: 'center',
    justifyContent: 'center',
  },
  input: {
    flex: 1,
    ...text.bodyLg,
    color: colors.onSurface,
    paddingVertical: 0,
  },
  pressed: {
    opacity: 0.8,
  },
});
