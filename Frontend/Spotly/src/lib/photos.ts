import * as ImagePicker from 'expo-image-picker';
import { notify } from './alert';
import type { PickedPhoto } from './api';
import { devError, devLog } from './log';

// Takes or picks one receipt photo. Returns null when cancelled or denied.
export async function pickPhoto(source: 'camera' | 'library'): Promise<PickedPhoto | null> {
  const options: ImagePicker.ImagePickerOptions = {
    mediaTypes: ['images'],
    // ~1-2 MB per photo: quick to upload and still sharp enough for OCR
    quality: 0.6,
    // iOS: hand back JPEG rather than HEIC; the backend reads JPEG and PNG only
    preferredAssetRepresentationMode: ImagePicker.UIImagePickerPreferredAssetRepresentationMode.Compatible,
  };

  if (source === 'camera') {
    const permission = await ImagePicker.requestCameraPermissionsAsync();
    if (!permission.granted) {
      notify('Camera access needed', 'Allow camera access in your phone settings to photograph a receipt.');
      return null;
    }
  }

  try {
    const result =
      source === 'camera'
        ? await ImagePicker.launchCameraAsync(options)
        : await ImagePicker.launchImageLibraryAsync(options);
    if (result.canceled || result.assets.length === 0) {
      devLog(`photo (${source}): cancelled`);
      return null;
    }
    const asset = result.assets[0];
    devLog(`photo (${source}) picked`, {
      uri: asset.uri,
      mimeType: asset.mimeType,
      size: `${asset.width}x${asset.height}`,
    });
    return { uri: asset.uri, mimeType: asset.mimeType, fileName: asset.fileName, file: asset.file };
  } catch (error) {
    devError(`photo (${source}) failed`, error instanceof Error ? error.message : error);
    notify('Photo unavailable', 'Could not open the camera or gallery on this device.');
    return null;
  }
}
