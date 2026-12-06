import { useState } from 'react';
import { Image, type ImageStyle, type StyleProp, StyleSheet, View, type ViewStyle } from 'react-native';
import { MaterialIcons } from '@expo/vector-icons';
import { colors } from '../constants/theme';
import type { IconName } from './Chrome';

type SpotImageProps = {
  uri?: string | null;
  style?: StyleProp<ViewStyle>;
  icon?: IconName;
};

// Remote image with a placeholder when there's no URL or the URL fails to load
export function SpotImage({ uri, style, icon = 'storefront' }: SpotImageProps) {
  const [failed, setFailed] = useState(false);

  if (!uri || failed) {
    return (
      <View style={[styles.fallback, style]}>
        <MaterialIcons name={icon} size={32} color={colors.onSurfaceVariant} />
      </View>
    );
  }

  return (
    <Image
      source={{ uri }}
      style={style as StyleProp<ImageStyle>}
      resizeMode="cover"
      onError={() => setFailed(true)}
    />
  );
}

const styles = StyleSheet.create({
  fallback: {
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: colors.surfaceLow,
  },
});
