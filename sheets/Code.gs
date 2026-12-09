function onOpen() {
  SpreadsheetApp.getUi().createMenu('CashCraft')
    .addItem('Set up sheets', 'setupSheets')
    .addItem('Connect to Gateway', 'connectGateway')
    .addSeparator()
    .addItem('Send selected transaction', 'sendTransaction')
    .addItem('Save selected budget', 'saveBudget')
    .addItem('Refresh report', 'refreshReport')
    .addToUi();
}

function setupSheets() {
  const book = SpreadsheetApp.getActive();
  const headers = {
    Transactions: ['Amount', 'Category', 'Description', 'Date', 'Saved ID'],
    Budgets: ['Category', 'Limit', 'Period', 'Status'],
    Report: ['From', 'To']
  };
  for (const [name, columns] of Object.entries(headers)) {
    const sheet = book.getSheetByName(name) || book.insertSheet(name);
    sheet.getRange(1, 1, 1, columns.length).setValues([columns]).setFontWeight('bold');
    sheet.setFrozenRows(1);
  }
  book.getSheetByName('Report').getRange('A4:C4')
    .setValues([['Category', 'Spent', 'Budget used (%)']]).setFontWeight('bold');
}

function connectGateway() {
  const ui = SpreadsheetApp.getUi();
  const url = ui.prompt('Public HTTPS URL of your Gateway', ui.ButtonSet.OK_CANCEL);
  if (url.getSelectedButton() !== ui.Button.OK) return;
  const base = url.getResponseText().trim().replace(/\/+$/, '');
  if (!/^https:\/\/[^/\s?#]+$/.test(base)) throw new Error('Enter an HTTPS origin without a path.');
  const token = ui.prompt('Paste your access token from /auth/login', ui.ButtonSet.OK_CANCEL);
  if (token.getSelectedButton() !== ui.Button.OK) return;
  const value = token.getResponseText().trim();
  if (!value) throw new Error('An access token is required.');
  PropertiesService.getUserProperties().setProperties({gateway: base, token: value});
}

function requestAPI(path, payload) {
  const settings = PropertiesService.getUserProperties().getProperties();
  if (!settings.gateway || !settings.token) throw new Error('Use CashCraft → Connect to Gateway first.');
  const options = {method: 'get', headers: {Authorization: 'Bearer ' + settings.token},
                   followRedirects: false, muteHttpExceptions: true};
  if (payload !== undefined) {
    options.method = 'post';
    options.contentType = 'application/json';
    options.payload = JSON.stringify(payload);
  }
  const response = UrlFetchApp.fetch(settings.gateway + path, options);
  if (response.getResponseCode() === 401) throw new Error('Log in again and update your token in Connect to Gateway.');
  const body = JSON.parse(response.getContentText());
  if (response.getResponseCode() >= 300) throw new Error(body.error || 'Gateway request failed.');
  return body;
}

function selectedRow(name, width) {
  const cell = SpreadsheetApp.getActiveRange();
  if (cell.getSheet().getName() !== name || cell.getRow() < 2)
    throw new Error('Select a data row on the ' + name + ' sheet.');
  return cell.getSheet().getRange(cell.getRow(), 1, 1, width);
}

function isoDate(value) {
  if (value instanceof Date)
    return Utilities.formatDate(value, SpreadsheetApp.getActive().getSpreadsheetTimeZone(), 'yyyy-MM-dd');
  return String(value).trim();
}

function sendTransaction() {
  const row = selectedRow('Transactions', 5);
  const [amount, category, description, date, savedID] = row.getValues()[0];
  if (savedID !== '') throw new Error('This row already has a saved transaction ID.');
  const tx = requestAPI('/api/transactions', {
    Amount: Number(amount), Category: String(category), Description: String(description), Date: isoDate(date)
  });
  row.getCell(1, 5).setValue(tx.ID);
}

function saveBudget() {
  const row = selectedRow('Budgets', 4);
  const [category, limit, period] = row.getValues()[0];
  requestAPI('/api/budgets', {Category: String(category), Limit: Number(limit), Period: String(period)});
  row.getCell(1, 4).setValue('Saved');
}

function refreshReport() {
  const sheet = SpreadsheetApp.getActive().getSheetByName('Report');
  const [from, to] = sheet.getRange('A2:B2').getValues()[0].map(isoDate);
  const report = requestAPI('/api/reports/summary?from=' + encodeURIComponent(from) + '&to=' + encodeURIComponent(to));
  const categories = new Set([...Object.keys(report.totals), ...Object.keys(report.budget_percent)]);
  const rows = Array.from(categories).sort().map(name => [
    name.startsWith('=') ? "'" + name : name,
    Object.hasOwn(report.totals, name) ? report.totals[name] : 0,
    Object.hasOwn(report.budget_percent, name) ? report.budget_percent[name] : ''
  ]);
  rows.push(['Total', report.total, '']);
  if (sheet.getLastRow() >= 5) sheet.getRange(5, 1, sheet.getLastRow() - 4, 3).clearContent();
  sheet.getRange(5, 1, rows.length, 3).setValues(rows);
}
