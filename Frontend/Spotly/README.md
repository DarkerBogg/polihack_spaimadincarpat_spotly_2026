# Spotly

Spotly is an Expo (React Native) app for receipt-verified reviews of places to
eat and drink. All data comes from the `receiptreviews` Go backend; the app has
no built-in sample data.

## Running the app with the backend

1. Start the backend (see its README): MariaDB with migrations `001`–`003`,
   Tesseract, a free Geoapify API key, then `make run`. It listens on port 8080.
   For the web build, keep `"cors_allowed_origins": ["http://localhost:8081"]`
   in its `config.jsonc`.
2. Install the app's dependencies (this also adds `expo-secure-store`, used to
   keep you signed in):

   ```bash
   npm install
   npx expo install --fix
   ```

3. `npx expo start`. By default the app calls the backend on the computer
   running the dev server, at port 8080. That works from Expo Go on a phone on
   the same Wi-Fi, from the Android emulator, and from the web build. To use
   another server, set `EXPO_PUBLIC_API_URL` (see `.env.example`). Production
   builds must use an `https://` URL.

### What needs data in the backend

- **Search** shows only active partner locations (rows in the backend's
  `partners` table). A spot a business adds stays "Not live yet" until it is
  added there.
- **Reviews** need a photo of a receipt from that spot, dated today.
- **Coupons** are issued automatically when users reach the review counts set
  in the backend's `coupons.rules`.

### Where the app talks to the backend

| File | Purpose |
|---|---|
| `src/lib/config.ts` | Backend URL |
| `src/lib/api.ts` | Typed client for every endpoint, token refresh, error handling |
| `src/lib/session.ts` | Saves the session (Keychain/Keystore; `localStorage` on web) |
| `src/context/AuthContext.tsx` | Signed-in account for all screens |
| `src/context/LocationContext.tsx` | Chosen city or GPS position for search |

---

This is an [Expo](https://expo.dev) project created with [`create-expo-app`](https://www.npmjs.com/package/create-expo-app).

## Get started

1. Install dependencies

   ```bash
   npm install
   ```

2. Start the app

   ```bash
   npx expo start
   ```

In the output, you'll find options to open the app in a

- [development build](https://docs.expo.dev/develop/development-builds/introduction/)
- [Android emulator](https://docs.expo.dev/workflow/android-studio-emulator/)
- [iOS simulator](https://docs.expo.dev/workflow/ios-simulator/)
- [Expo Go](https://expo.dev/go), a limited sandbox for trying out app development with Expo

You can start developing by editing the files inside the **src/app** directory. This project uses [file-based routing](https://docs.expo.dev/router/introduction).

## Get a fresh project

When you're ready, run:

```bash
npm run reset-project
```

This command will move the starter code to the **example** directory and create a blank **src/app** directory where you can start developing.

### Other setup steps

- To set up ESLint for linting, run `npx expo lint`, or follow our guide on ["Using ESLint and Prettier"](https://docs.expo.dev/guides/using-eslint/)
- If you'd like to set up unit testing, follow our guide on ["Unit Testing with Jest"](https://docs.expo.dev/develop/unit-testing/)
- Learn more about the TypeScript setup in this template in our guide on ["Using TypeScript"](https://docs.expo.dev/guides/typescript/)

## Learn more

To learn more about developing your project with Expo, look at the following resources:

- [Expo documentation](https://docs.expo.dev/): Learn fundamentals, or go into advanced topics with our [guides](https://docs.expo.dev/guides).
- [Learn Expo tutorial](https://docs.expo.dev/tutorial/introduction/): Follow a step-by-step tutorial where you'll create a project that runs on Android, iOS, and the web.

## Join the community

Join our community of developers creating universal apps.

- [Expo on GitHub](https://github.com/expo/expo): View our open source platform and contribute.
- [Discord community](https://chat.expo.dev): Chat with Expo users and ask questions.
