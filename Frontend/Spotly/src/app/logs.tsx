import { useEffect, useState } from 'react';
import { FlatList, Share, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { useRouter } from 'expo-router';
import { HeaderBar, PillButton, TitleRow } from '../components/Chrome';
import { API_URL } from '../lib/config';
import { clearLogEntries, getLogEntries, type LogEntry, logAsText, subscribeLog } from '../lib/log';
import { goBackOr } from '../lib/navigation';
import { colors, fonts, radius, spacing, text } from '../constants/theme';

// Development log viewer: every request, response, error and photo pick,
// newest first. Reached from the "Dev log" buttons, which only exist in
// development builds.
export default function LogsScreen() {
  const router = useRouter();
  const [entries, setEntries] = useState<LogEntry[]>(() => [...getLogEntries()].reverse());

  useEffect(
    () =>
      subscribeLog(() => {
        setEntries([...getLogEntries()].reverse());
      }),
    []
  );

  const share = () => {
    Share.share({ message: `Spotly dev log (API ${API_URL})\n\n${logAsText()}` }).catch(() => {});
  };

  return (
    <SafeAreaView style={styles.screen} edges={['top', 'bottom']}>
      <HeaderBar />
      <TitleRow onBack={() => goBackOr(router, '/home')} backLabel="Go back" title="Dev log" icon="bug-report" />

      <View style={styles.actions}>
        <Text style={styles.api} selectable>
          API: {API_URL}
        </Text>
        <View style={styles.buttons}>
          <View style={styles.flex}>
            <PillButton label="Share / copy" icon="ios-share" onPress={share} centered />
          </View>
          <View style={styles.flex}>
            <PillButton label="Clear" icon="delete-sweep" onPress={clearLogEntries} centered />
          </View>
        </View>
      </View>

      <FlatList
        style={styles.flex}
        data={entries}
        keyExtractor={(_, i) => String(entries.length - i)}
        contentContainerStyle={styles.list}
        ListEmptyComponent={
          <Text style={styles.empty}>Nothing logged yet. Use the app, then come back here.</Text>
        }
        renderItem={({ item }) => (
          <View style={[styles.entry, item.level === 'error' && styles.entryError]}>
            <Text style={styles.line} selectable>
              <Text style={styles.time}>{item.time} </Text>
              {item.level === 'error' ? '✖ ' : ''}
              {item.message}
            </Text>
            {item.details ? (
              <Text style={styles.details} selectable>
                {item.details}
              </Text>
            ) : null}
          </View>
        )}
      />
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
  actions: {
    paddingHorizontal: spacing.pageMargin,
    gap: spacing.sm,
    paddingBottom: spacing.sm,
  },
  api: {
    ...text.labelSm,
    color: colors.onSurfaceVariant,
  },
  buttons: {
    flexDirection: 'row',
    gap: spacing.sm,
  },
  list: {
    paddingHorizontal: spacing.pageMargin,
    paddingBottom: spacing.lg,
    gap: spacing.xs,
  },
  empty: {
    ...text.bodyMd,
    color: colors.onSurfaceVariant,
    textAlign: 'center',
    paddingTop: spacing.xl,
  },
  entry: {
    backgroundColor: colors.surfaceLowest,
    borderRadius: radius.base,
    borderWidth: 1,
    borderColor: colors.outlineVariant,
    padding: spacing.sm,
  },
  entryError: {
    borderColor: colors.danger,
  },
  line: {
    fontFamily: fonts.mono,
    fontSize: 12,
    lineHeight: 17,
    color: colors.onSurface,
  },
  time: {
    color: colors.outline,
  },
  details: {
    fontFamily: fonts.mono,
    fontSize: 11,
    lineHeight: 15,
    color: colors.onSurfaceVariant,
    paddingTop: spacing.xs,
  },
});
