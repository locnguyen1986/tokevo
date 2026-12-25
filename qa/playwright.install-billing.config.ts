import base from './playwright.install.config';

export default { ...base, testDir: './install/billing', testIgnore: [], globalSetup: undefined };
