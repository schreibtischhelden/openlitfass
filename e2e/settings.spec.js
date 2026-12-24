import { expect, test, t } from './fixtures.js';

const radio = (page, name) => page.getByRole('group', { name: t('settings.theme') }).getByRole('radio', { name });

async function chooseDarkByKeyboard(page) {
  await page.goto('/');
  await page.getByRole('link', { name: t('settings.label'), exact: true }).click();
  await expect(radio(page, t('settings.themeSystem'))).toBeChecked();
  // Space rather than the arrow keys: WebKit does not wrap around in a group.
  await radio(page, t('settings.themeDark')).press('Space');
  await expect(radio(page, t('settings.themeDark'))).toBeChecked();
}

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

test('after deleting an entry the focus goes on to the next control', async ({ page }) => {
  await chooseDarkByKeyboard(page);
  await page.getByRole('button', { name: t('storage.delete'), exact: true }).press('Enter');

  await expect(page.getByText(t('storage.none'))).toBeVisible();
  await expect(radio(page, t('settings.themeSystem'))).toBeChecked();
  await expect(page.getByRole('button', { name: t('storage.clear') })).toBeFocused();
});
