import { useState } from 'react';
import {
  KeyboardAvoidingView,
  type KeyboardTypeOptions,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  type TextInputProps,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { type Href, useLocalSearchParams, useRouter } from 'expo-router';
import { FadeIn } from '../components/FadeIn';
import { Field } from '../components/Field';
import { HeaderBar, PillButton, TitleRow } from '../components/Chrome';
import { HomeShapes } from '../components/HomeShapes';
import { login, registerBusiness, registerUser, toApiError } from '../lib/api';
import { goBackOr } from '../lib/navigation';
import { colors, spacing, text } from '../constants/theme';

type Mode = 'personalIn' | 'personalUp' | 'businessIn' | 'businessUp';

type FieldKey = 'login' | 'username' | 'email' | 'password' | 'receiptName';

type FieldDef = {
  key: FieldKey;
  label: string;
  placeholder: string;
  secure?: boolean;
  keyboardType?: KeyboardTypeOptions;
  autoCapitalize?: TextInputProps['autoCapitalize'];
  hint?: string;
};

type FormDef = {
  fields: FieldDef[];
  submitLabel: string;
  submitTo: Href;
  submit: (values: Record<FieldKey, string>) => Promise<unknown>;
  links: { label: string; to: Mode }[];
};

const EMAIL: FieldDef = {
  key: 'email',
  label: 'Email',
  placeholder: 'Enter your email',
  keyboardType: 'email-address',
  autoCapitalize: 'none',
};
const LOGIN: FieldDef = {
  key: 'login',
  label: 'Email or username',
  placeholder: 'Enter your email or username',
  keyboardType: 'email-address',
  autoCapitalize: 'none',
};
const BUSINESS_EMAIL: FieldDef = { ...EMAIL, placeholder: 'Enter your business email' };
const PASSWORD: FieldDef = {
  key: 'password',
  label: 'Password',
  placeholder: 'Enter your password',
  secure: true,
  autoCapitalize: 'none',
};
const NEW_PASSWORD: FieldDef = {
  ...PASSWORD,
  placeholder: 'Choose a password',
  hint: 'At least 10 characters. A short phrase works well.',
};
const USERNAME: FieldDef = {
  key: 'username',
  label: 'Username',
  placeholder: 'Enter your username',
  autoCapitalize: 'none',
  hint: '3-50 letters, digits, _ . or -',
};
const RECEIPT_NAME: FieldDef = {
  key: 'receiptName',
  label: 'Legal business name',
  placeholder: 'e.g. Meron Coffee SRL',
  autoCapitalize: 'words',
  hint: 'Exactly as printed on your receipts. We check it when you add a spot.',
};

const FORMS: Record<Mode, FormDef> = {
  personalIn: {
    fields: [LOGIN, PASSWORD],
    submitLabel: 'Sign in',
    submitTo: '/personal',
    submit: (v) => login('user', v.login, v.password),
    links: [
      { label: 'Sign up for an account instead', to: 'personalUp' },
      { label: 'Switch to a Business Account', to: 'businessIn' },
    ],
  },
  personalUp: {
    fields: [USERNAME, EMAIL, NEW_PASSWORD],
    submitLabel: 'Sign up',
    submitTo: '/personal',
    submit: (v) => registerUser(v.username, v.email, v.password),
    links: [
      { label: 'Sign into your account instead', to: 'personalIn' },
      { label: 'Switch to a Business Account', to: 'businessUp' },
    ],
  },
  businessIn: {
    fields: [BUSINESS_EMAIL, PASSWORD],
    submitLabel: 'Sign in',
    submitTo: '/business',
    submit: (v) => login('business', v.email, v.password),
    links: [
      { label: 'Sign up for an account instead', to: 'businessUp' },
      { label: 'Switch to a Personal Account', to: 'personalIn' },
    ],
  },
  businessUp: {
    fields: [RECEIPT_NAME, BUSINESS_EMAIL, NEW_PASSWORD],
    submitLabel: 'Sign up',
    submitTo: '/business',
    submit: (v) => registerBusiness(v.email, v.password, v.receiptName),
    links: [
      { label: 'Sign into the account instead', to: 'businessIn' },
      { label: 'Switch to a Personal Account', to: 'personalUp' },
    ],
  },
};

const STAGGER_MS = 75;

export default function CredentialsScreen() {
  const router = useRouter();
  // reason=review: opened from "Leave a review"; return there after signing in
  const { reason } = useLocalSearchParams<{ reason?: string }>();
  const [mode, setMode] = useState<Mode>('personalIn');
  const [values, setValues] = useState<Partial<Record<FieldKey, string>>>({});
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const form = FORMS[mode];
  const isPersonal = mode === 'personalIn' || mode === 'personalUp';

  const setValue = (key: FieldKey, value: string) => {
    setValues((current) => ({ ...current, [key]: value }));
  };

  const switchMode = (next: Mode) => {
    setMode(next);
    setError(null);
  };

  const submit = async () => {
    const missing = form.fields.find((field) => !(values[field.key] ?? '').trim());
    if (missing) {
      setError(`Please enter your ${missing.label.toLowerCase()}.`);
      return;
    }
    const trimmed = Object.fromEntries(
      Object.entries(values).map(([key, value]) => [key, key === 'password' ? value : value?.trim()])
    ) as Record<FieldKey, string>;
    setSubmitting(true);
    setError(null);
    try {
      await form.submit(trimmed);
      setValues({});
      if (reason === 'review' && isPersonal && router.canGoBack()) {
        router.back();
      } else {
        router.replace(form.submitTo);
      }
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
        onBack={() => goBackOr(router, '/home')}
        backLabel="Go back to home"
        title="Credentials"
        icon="person"
      />

      <HomeShapes position="bottom" height={288} />

      <KeyboardAvoidingView
        style={styles.flex}
        behavior={Platform.OS === 'ios' ? 'padding' : undefined}
      >
        <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
          {reason === 'review' && isPersonal && (
            <Text style={styles.notice}>Sign in with a personal account to leave a review.</Text>
          )}
          {/* Remounting by key replays the staggered fade-in when the form changes */}
          {form.fields.map((field, i) => (
            <FadeIn key={`${mode}-${field.key}`} delay={i * STAGGER_MS}>
              <Field
                label={field.label}
                placeholder={field.placeholder}
                value={values[field.key] ?? ''}
                onChangeText={(value) => setValue(field.key, value)}
                secureTextEntry={field.secure}
                keyboardType={field.keyboardType}
                autoCapitalize={field.autoCapitalize}
                autoCorrect={false}
                onSubmitEditing={i === form.fields.length - 1 ? submit : undefined}
              />
              {field.hint && <Text style={styles.hint}>{field.hint}</Text>}
            </FadeIn>
          ))}

          <FadeIn key={`${mode}-actions`} delay={form.fields.length * STAGGER_MS}>
            <View style={styles.actions}>
              {error && <Text style={styles.error}>{error}</Text>}
              <PillButton
                label={submitting ? 'Please wait…' : form.submitLabel}
                onPress={submit}
                disabled={submitting}
                centered
              />
              {form.links.map((link) => (
                <Pressable
                  key={link.to}
                  onPress={() => switchMode(link.to)}
                  accessibilityRole="button"
                  hitSlop={6}
                >
                  <Text style={styles.link}>{link.label}</Text>
                </Pressable>
              ))}
            </View>
          </FadeIn>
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
  actions: {
    gap: spacing.sm,
    paddingTop: spacing.sm,
  },
  notice: {
    ...text.bodyLg,
    color: colors.primary,
    paddingLeft: spacing.md,
  },
  hint: {
    ...text.labelSm,
    color: colors.onSurfaceVariant,
    paddingLeft: spacing.md,
    paddingTop: spacing.xs,
  },
  error: {
    ...text.bodyMd,
    color: colors.danger,
    textAlign: 'center',
  },
  link: {
    ...text.bodyMd,
    color: colors.primary,
    textAlign: 'center',
    textDecorationLine: 'underline',
    paddingVertical: spacing.xs,
  },
});
