/** Addresses that more than one file needs. */
export const SITE = 'https://keelgate.evoelsewhere.asia';
export const REPO = 'https://github.com/evoelsewhere/keelgate';
export const FACTORY_REPO = 'https://github.com/evoelsewhere/keelgate-factory';
/** The demo of the console, or null in a build without it (WITHOUT_DEMO=1), which then links to none. */
export const DEMO = process.env.WITHOUT_DEMO ? null : '/demo/';
export const TAGLINE = 'Run your own agent factory';
export const SUMMARY =
  'keelgate is an open source platform you host yourself. AI agents take work from a ticket to a pull request, and you control what each of them may do.';
