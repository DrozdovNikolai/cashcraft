function onOpen() {
  SpreadsheetApp.getUi().createMenu('CashCraft')
    .addItem('Подготовить листы', 'setupSheets')
    .addItem('Войти или зарегистрироваться', 'showLogin')
    .addItem('Выйти', 'logout')
    .addSeparator()
    .addItem('Отправить выбранную транзакцию', 'sendTransaction')
    .addItem('Сохранить выбранный бюджет', 'saveBudget')
    .addItem('Обновить отчёт', 'refreshReport')
    .addSeparator()
    .addItem('Включить отправку по галочке', 'enableCheckboxes')
    .addItem('Выключить отправку по галочке', 'disableCheckboxes')
    .addToUi();
}

function setupSheets() {
  const book = SpreadsheetApp.getActive();
  const sheets = [
    ['Транзакции', 'Transactions', ['Сумма', 'Категория', 'Описание', 'Дата', 'ID', 'Отправить', 'Статус'], 6],
    ['Бюджеты', 'Budgets', ['Категория', 'Лимит', 'Период', 'Статус', 'Отправить'], 5],
    ['Отчёт', 'Report', ['С', 'По', 'Обновлено', 'Кеш отчёта'], 0]
  ];
  for (const [name, oldName, headers, checkbox] of sheets) {
    const sheet = book.getSheetByName(name) || book.getSheetByName(oldName) || book.insertSheet(name);
    if (sheet.getName() === oldName) sheet.setName(name);
    if (sheet.getMaxColumns() < headers.length)
      sheet.insertColumnsAfter(sheet.getMaxColumns(), headers.length - sheet.getMaxColumns());
    if (sheet.getMaxRows() < 100) sheet.insertRowsAfter(sheet.getMaxRows(), 100 - sheet.getMaxRows());
    sheet.getRange(1, 1, 1, headers.length).setValues([headers]).setFontWeight('bold');
    sheet.setFrozenRows(1);
    if (checkbox) {
      const rule = SpreadsheetApp.newDataValidation().requireCheckbox().build();
      sheet.getRange(2, checkbox, sheet.getMaxRows() - 1).setDataValidation(rule);
      sheet.setColumnWidth(name === 'Транзакции' ? 7 : 4, 240);
    }
  }
  const report = book.getSheetByName('Отчёт');
  report.getRange('A4:C4').setValues([['Категория', 'Потрачено', 'Бюджет, %']]).setFontWeight('bold');
  report.setColumnWidth(3, 170);
}

function showLogin() {
  const dialog = HtmlService.createTemplate(`
    <style>
      body {font: 14px Arial; color: #23364a; margin: 14px}
      input:not([type=checkbox]) {display:block; box-sizing:border-box; width:100%; padding:9px; margin:5px 0 14px;
        border:1px solid #aebfc8; border-radius:4px; font:inherit}
      input {accent-color:#12604d}
      input:focus {outline:2px solid #12604d}
      button {display:block; margin-top:16px; padding:9px 24px; color:white; background:#12604d; border:0;
        border-radius:4px; cursor:pointer; font:inherit}
      button:disabled {opacity:.6; cursor:wait}
      #error {color:#b12424}
    </style>
    <form>
      <label>Адрес Gateway<input type="url" name="gateway" value="<?= gateway ?>" placeholder="https://example.com" required></label>
      <label>Логин<input name="username" autocomplete="username" required></label>
      <label>Пароль<input name="password" type="password" required></label>
      <label><input name="register" type="checkbox"> Создать аккаунт перед входом</label>
      <button>Войти</button>
      <p id="error" role="alert"></p>
    </form>
    <script>
      document.querySelector('form').onsubmit = function(event) {
        event.preventDefault();
        const fields = this.elements;
        const button = this.querySelector('button');
        button.disabled = true;
        google.script.run.withSuccessHandler(() => google.script.host.close())
          .withFailureHandler(err => {
            document.getElementById('error').textContent = err.message;
            button.disabled = false;
          }).authenticate(fields.gateway.value, fields.username.value, fields.password.value, fields.register.checked);
      };
    </script>`);
  dialog.gateway = PropertiesService.getUserProperties().getProperty('gateway') || '';
  SpreadsheetApp.getUi().showModalDialog(dialog.evaluate().setWidth(380).setHeight(350), 'Вход в CashCraft');
}

function authenticate(url, username, password, register) {
  const gateway = url.trim().replace(/\/+$/, '');
  if (!/^https:\/\/[a-zA-Z0-9.-]+(:\d+)?$/.test(gateway))
    throw new Error('Укажите HTTPS-адрес сервера без пути.');
  const credentials = {username: username.trim(), password};
  if (register) request_(gateway + '/auth/register', credentials);
  const {body} = request_(gateway + '/auth/login', credentials);
  if (!body.access_token) throw new Error('Сервер не вернул токен.');
  PropertiesService.getUserProperties().setProperties({gateway, token: body.access_token});
}

function logout() {
  PropertiesService.getUserProperties().deleteProperty('token');
  SpreadsheetApp.getActive().toast('Вы вышли из CashCraft.');
}

function request_(url, payload, token) {
  const options = {method: 'get', followRedirects: false, muteHttpExceptions: true};
  if (token) options.headers = {Authorization: 'Bearer ' + token};
  if (payload !== undefined) {
    options.method = 'post';
    options.contentType = 'application/json';
    options.payload = JSON.stringify(payload);
  }
  const response = UrlFetchApp.fetch(url, options);
  const code = response.getResponseCode();
  if (code === 401) throw new Error(token ? 'Войдите в CashCraft заново.' : 'Неверный логин или пароль.');
  if (code === 409) throw new Error(token ? 'Превышен бюджет.' : 'Такой логин уже занят.');
  if (code === 400 && !token) throw new Error('Проверьте логин и пароль. Длина пароля от 8 до 72 байт.');
  if (code >= 300) throw new Error('Ошибка HTTP ' + code + '. Проверьте данные и адрес сервера.');
  const headers = response.getHeaders();
  const key = Object.keys(headers).find(name => name.toLowerCase() === 'x-cache');
  return {body: JSON.parse(response.getContentText()), cache: headers[key]};
}

function requestAPI_(path, payload) {
  const {gateway, token} = PropertiesService.getUserProperties().getProperties();
  if (!gateway || !token) throw new Error('Сначала войдите через меню CashCraft.');
  return request_(gateway + path, payload, token);
}

function isoDate_(value) {
  if (value instanceof Date)
    return Utilities.formatDate(value, SpreadsheetApp.getActive().getSpreadsheetTimeZone(), 'yyyy-MM-dd');
  return String(value).trim();
}

function sendTransaction() {
  sendSelected_('Транзакции');
}

function saveBudget() {
  sendSelected_('Бюджеты');
}

function sendSelected_(name) {
  const cell = SpreadsheetApp.getActiveRange();
  if (cell.getSheet().getName() !== name || cell.getRow() < 2)
    throw new Error('Выберите строку с данными на листе «' + name + '».');
  sendRow_(cell.getSheet(), cell.getRow());
}

function sendRow_(sheet, row, checkbox) {
  const lock = LockService.getDocumentLock();
  lock.waitLock(10000);
  const transaction = sheet.getName() === 'Транзакции';
  const status = sheet.getRange(row, transaction ? 7 : 4);
  try {
    if (checkbox && !checkbox.isChecked()) return;
    if (transaction) {
      const [amount, category, description, date, id] = sheet.getRange(row, 1, 1, 5).getValues()[0];
      if (id !== '') {
        status.setValue('Уже отправлено');
        return;
      }
      const {body} = requestAPI_('/api/transactions', {
        Amount: Number(amount), Category: String(category), Description: String(description), Date: isoDate_(date)
      });
      sheet.getRange(row, 5).setValue(body.ID);
    } else {
      const [category, limit, period] = sheet.getRange(row, 1, 1, 3).getValues()[0];
      const periods = {'Месяц': 'monthly', 'Год': 'yearly', 'Без срока': ''};
      requestAPI_('/api/budgets', {
        Category: String(category), Limit: Number(limit), Period: Object.hasOwn(periods, period) ? periods[period] : String(period)
      });
    }
    status.setValue('Сохранено');
  } catch (error) {
    status.setValue(error.message);
  } finally {
    if (checkbox) checkbox.uncheck();
    SpreadsheetApp.flush();
    lock.releaseLock();
  }
}

function enableCheckboxes() {
  setupSheets();
  const book = SpreadsheetApp.getActive();
  if (!ScriptApp.getProjectTriggers().some(t => t.getHandlerFunction() === 'sendCheckedRow'))
    ScriptApp.newTrigger('sendCheckedRow').forSpreadsheet(book).onEdit().create();
  book.toast('Чтобы отправить строку, поставьте галочку в столбце «Отправить».');
}

function disableCheckboxes() {
  for (const trigger of ScriptApp.getProjectTriggers()) {
    if (trigger.getHandlerFunction() === 'sendCheckedRow') ScriptApp.deleteTrigger(trigger);
  }
  SpreadsheetApp.getActive().toast('Отправка по галочке отключена.');
}

function sendCheckedRow(event) {
  const cell = event.range;
  if (String(event.value).toUpperCase() !== 'TRUE' || cell.getRow() < 2 || cell.getNumRows() !== 1 || cell.getNumColumns() !== 1) return;
  const sheet = cell.getSheet();
  const column = {'Транзакции': 6, 'Бюджеты': 5}[sheet.getName()];
  if (cell.getColumn() !== column) return;
  // Installable triggers run under the account that created them.
  const editor = event.user && event.user.getEmail();
  if (!editor || editor !== Session.getEffectiveUser().getEmail()) {
    cell.uncheck();
    sheet.getRange(cell.getRow(), column === 6 ? 7 : 4).setValue('Отправьте строку через меню CashCraft.');
    return;
  }
  sendRow_(sheet, cell.getRow(), cell);
}

function refreshReport() {
  const sheet = SpreadsheetApp.getActive().getSheetByName('Отчёт');
  const [from, to] = sheet.getRange('A2:B2').getValues()[0].map(isoDate_);
  const {body: report, cache} = requestAPI_('/api/reports/summary?from=' + encodeURIComponent(from) + '&to=' + encodeURIComponent(to));
  const categories = new Set([...Object.keys(report.totals), ...Object.keys(report.budget_percent)]);
  const rows = Array.from(categories).sort().map(name => [
    name.startsWith('=') ? "'" + name : name,
    Object.hasOwn(report.totals, name) ? report.totals[name] : 0,
    Object.hasOwn(report.budget_percent, name) ? report.budget_percent[name] : ''
  ]);
  rows.push(['Итого', report.total, '']);
  if (sheet.getLastRow() >= 5) sheet.getRange(5, 1, sheet.getLastRow() - 4, 3).clearContent();
  sheet.getRange(5, 1, rows.length, 3).setValues(rows);
  sheet.getRange('C2').setValue(new Date()).setNumberFormat('dd.MM.yyyy HH:mm:ss');
  sheet.getRange('D2').setValue(cache || 'Нет данных');
}
