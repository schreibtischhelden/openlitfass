import { at, EVENTS, EVENTS_PATH, expect, language, other, pathOf, t, test } from './fixtures.js';

const radio = (page, name) => page.getByRole('group', { name: t('settings.theme') }).getByRole('radio', { name });
const heading = (page) => page.getByRole('heading', { level: 2, name: t('settings.label') });
const confirmation = (page) => page.getByRole('dialog', { name: t('storage.confirm') });
const stored = (page) => page.evaluate(() => Object.keys(localStorage).filter((key) => key.startsWith('openlitfass:')));

async function chooseDarkByKeyboard(page) {
  await page.goto(EVENTS_PATH);
  await page.getByRole('link', { name: t('settings.label'), exact: true }).click();
  await expect(radio(page, t('settings.themeSystem'))).toBeChecked();
  // Space rather than the arrow keys: WebKit does not wrap around in a group.
  await radio(page, t('settings.themeDark')).press('Space');
  await expect(radio(page, t('settings.themeDark'))).toBeChecked();
}

test('the address of the settings leads to their section', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 500 });
  await page.goto(at('settings'));
  await expect(heading(page)).toBeInViewport();

  await page.goto(at('saved'));
  await page.locator('#siteFooter').getByRole('link', { name: t('settings.label') }).click();
  await expect(heading(page)).toBeFocused();
  await expect(heading(page)).toBeInViewport();
  await expect(page).toHaveTitle(new RegExp(`^${t('settings.label')} – `));
});

test('a setting can be changed with the keyboard and survives a reload', async ({ page }) => {
  await chooseDarkByKeyboard(page);
  await expect(page.getByRole('status').filter({ hasText: t('settings.saved') })).toBeVisible();
  await expect(page.getByRole('button', { name: t('theme.toDark') })).toHaveAttribute('aria-pressed', 'true');

  await page.reload();
  await expect(radio(page, t('settings.themeDark'))).toBeChecked();
});

test('the focus stays on the chosen setting', async ({ page }) => {
  await chooseDarkByKeyboard(page);
  await expect(radio(page, t('settings.themeDark'))).toBeFocused();
});

test('the toggle in the header and the setting agree', async ({ page }) => {
  await page.goto(at('settings'));
  await page.getByRole('button', { name: t('theme.toDark') }).click();
  await expect(radio(page, t('settings.themeDark'))).toBeChecked();
});

test('after deleting an entry the focus goes on to the next control', async ({ page }) => {
  await chooseDarkByKeyboard(page);
  await page.locator('summary', { hasText: t('storage.heading') }).press('Enter');
  const remove = page.getByRole('button', { name: `${t('storage.delete')}: ${t('storage.settings')}` });
  await remove.press('Enter');
  await expect(confirmation(page).getByRole('listitem')).toHaveText([t('storage.settings')]);
  await confirmation(page).getByRole('button', { name: t('storage.delete') }).press('Enter');

  await expect(page.getByText(t('storage.none'))).toBeVisible();
  await expect(radio(page, t('settings.themeSystem'))).toBeChecked();
  await expect(page.getByRole('button', { name: t('storage.clear') })).toBeFocused();
});

test('deleting all data names it and asks first', async ({ page }) => {
  await page.goto(EVENTS_PATH);
  await page.evaluate(() => navigator.serviceWorker.ready.then(() => true));
  await page.getByRole('button', { name: `${t('event.save')}: ${EVENTS.market}` }).click();
  await page.getByRole('button', { name: t('theme.toDark') }).click();
  await page.goto(at('settings'));
  const clear = page.getByRole('button', { name: t('storage.clear') });

  await clear.click();
  await expect(confirmation(page).getByRole('listitem')).toHaveText(
    [t('storage.savedEvents', { count: 1 }), t('storage.settings'), t('storage.offlineEntry')], { useInnerText: true });
  await expect(confirmation(page).getByRole('button', { name: t('common.cancel') })).toBeFocused();
  await confirmation(page).getByRole('button', { name: t('common.cancel') }).click();
  await expect(confirmation(page)).toBeHidden();
  await expect(clear).toBeFocused();
  expect(await stored(page)).toHaveLength(2);

  await clear.click();
  await page.keyboard.press('Escape');
  await expect(confirmation(page)).toBeHidden();
  expect(await stored(page)).toHaveLength(2);

  await clear.click();
  await confirmation(page).getByRole('button', { name: t('storage.delete') }).click();
  await expect(page.getByRole('status').filter({ hasText: t('storage.cleared') })).toBeVisible();
  expect(await stored(page)).toEqual([]);
  expect(await page.evaluate(() => caches.keys())).toEqual([]);
  await expect(page.locator('#savedCount')).toBeHidden();
  await expect(radio(page, t('settings.themeSystem'))).toBeChecked();
});

test('the language leads to the same view in the other language and is remembered', async ({ page }) => {
  const languages = page.getByRole('group', { name: t('settings.language') });
  await page.goto(`${pathOf('settings')}?utm_source=flyer`);
  await expect(languages.getByRole('link')).toHaveText(language === 'de' ? ['Deutsch', 'English'] : ['English', 'Deutsch']);
  await expect(languages.locator('[aria-current]')).toHaveAttribute('hreflang', language);

  await languages.locator(`a[hreflang="${other}"]`).click();
  await expect(page).toHaveURL(`${pathOf('settings', other)}?utm_source=flyer`);
  await expect(page.locator('html')).toHaveAttribute('lang', other);

  // The stored choice wins over the language of the browser.
  await page.goto('/');
  await expect(page).toHaveURL(pathOf('events', other));

  // Back to the language of the site: language.js must not send the visitor away again.
  await page.goto(pathOf('settings', other));
  await page.locator(`#settingsSection a[hreflang="${language}"]`).click();
  await expect(page).toHaveURL(at('settings'));
  await expect(page.locator('html')).toHaveAttribute('lang', language);
});
