import { expect, test } from './fixtures.js';

const radio = (page, name) => page.getByRole('group', { name: 'Farbschema' }).getByRole('radio', { name });

async function chooseDarkByKeyboard(page) {
  await page.goto('/');
  await page.getByRole('link', { name: 'Einstellungen', exact: true }).click();
  await expect(radio(page, 'Wie das Gerät')).toBeChecked();
  // Space rather than the arrow keys: WebKit does not wrap around in a group.
  await radio(page, 'Dunkel').press('Space');
  await expect(radio(page, 'Dunkel')).toBeChecked();
}

test('a setting can be changed with the keyboard and survives a reload', async ({ page }) => {
  await chooseDarkByKeyboard(page);
  await expect(page.getByRole('status').filter({ hasText: 'Gespeichert' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Dunkles Farbschema' })).toHaveAttribute('aria-pressed', 'true');

  await page.reload();
  await expect(radio(page, 'Dunkel')).toBeChecked();
});

test('the focus stays on the chosen setting', async ({ page }) => {
  await chooseDarkByKeyboard(page);
  await expect(radio(page, 'Dunkel')).toBeFocused();
});

test('after deleting an entry the focus goes on to the next control', async ({ page }) => {
  await chooseDarkByKeyboard(page);
  await page.getByRole('button', { name: 'Löschen', exact: true }).press('Enter');

  await expect(page.getByText('Zurzeit ist nichts gespeichert.')).toBeVisible();
  await expect(radio(page, 'Wie das Gerät')).toBeChecked();
  await expect(page.getByRole('button', { name: 'Alle Daten auf diesem Gerät löschen' })).toBeFocused();
});
