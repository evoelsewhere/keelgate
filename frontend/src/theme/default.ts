/**
 * The keelgate default theme's logo and product name. Hades holds no keelgate identity.
 * `getBrand()` (server) and `useBrand()` (client) return this overlaid by the deployment's theme.
 */
export interface IdentityTheme {
  readonly productName: string;
  /** Logo source per mode. */
  readonly logo: { readonly dark: string; readonly light: string };
  /** Favicon source per mode. Absent on the keelgate default, where `app/icon.svg` supplies it. */
  readonly favicon?: { readonly dark?: string; readonly light?: string };
}

export const defaultTheme: IdentityTheme = {
  productName: 'keelgate',
  logo: {
    dark: '/brand/keelgate-logo-dark.svg',
    light: '/brand/keelgate-logo-light.svg',
  },
};
