// Saves leads in your Google Drive as:
//   Leads / <country> / <business type> / <state> (Google Sheet) / <city> (tab)
//
// Setup: paste this at script.google.com, set TOKEN, run "setup" once, then
// Deploy > New deployment > Web app (Execute as: Me, Who has access: Anyone).

const TOKEN = 'CHANGE-ME'; // long random text; the same as SHEET_TOKEN in .env
const ROOT_FOLDER = 'Leads';

// Columns: [title in the sheet, JSON name sent by the scraper].
// To add a column, add a line at the END.
const COLUMNS = [
  ['Name', 'name'],
  ['Category', 'category'],
  ['Phone', 'phone'],
  ['Email', 'email'],
  ['Other Emails', 'other_emails'],
  ['Website', 'website'],
  ['Street', 'street'],
  ['City', 'city'],
  ['State', 'state'],
  ['Postal Code', 'postal_code'],
  ['Rating', 'rating'],
  ['Reviews', 'review_count'],
  ['Maps Link', 'maps_link'],
  ['Place ID', 'place_id'], // used to detect duplicates
  ['Date', 'date'],
];

// Run this once by hand. Google asks for permission, then the folder is created.
function setup() {
  checkToken();
  const folder = getFolder(DriveApp.getRootFolder(), ROOT_FOLDER);
  SpreadsheetApp.flush();
  Logger.log('Ready. Leads will be saved in: ' + folder.getUrl());
}

// Google runs this when the scraper sends leads.
function doPost(e) {
  const lock = LockService.getScriptLock(); // one request at a time
  try {
    checkToken();
    const data = JSON.parse(e.postData.contents);
    if (data.token !== TOKEN) return reply({ error: 'wrong token' });
    for (const field of ['country', 'business_type', 'city']) {
      if (!data[field]) return reply({ error: field + ' is missing; update the scraper' });
    }

    lock.waitLock(60000);

    const root = getFolder(DriveApp.getRootFolder(), ROOT_FOLDER);
    const country = getFolder(root, data.country);
    const business = getFolder(country, titleCase(data.business_type));
    const file = getSpreadsheet(business, data.state || 'Unknown state');
    const sheet = getTab(file, data.city);

    return reply({ added: addLeads(sheet, data.places || []) });
  } catch (err) {
    return reply({ error: String(err) });
  } finally {
    lock.releaseLock();
  }
}

function addLeads(sheet, places) {
  const idColumn = COLUMNS.findIndex(c => c[1] === 'place_id') + 1;
  const lastRow = sheet.getLastRow();
  const saved = new Set();
  if (lastRow > 1) {
    sheet.getRange(2, idColumn, lastRow - 1, 1).getValues().forEach(row => saved.add(String(row[0])));
  }

  const today = Utilities.formatDate(new Date(), Session.getScriptTimeZone(), 'yyyy-MM-dd');
  const rows = [];
  places.forEach(place => {
    const id = String(place.place_id || place.maps_link);
    if (saved.has(id)) return; // skip duplicates
    saved.add(id);
    const lead = Object.assign({}, place, { place_id: id, date: today });
    rows.push(COLUMNS.map(c => toCell(lead[c[1]])));
  });

  if (rows.length > 0) {
    const missing = lastRow + rows.length - sheet.getMaxRows();
    if (missing > 0) sheet.insertRowsAfter(sheet.getMaxRows(), missing);
    sheet.getRange(lastRow + 1, 1, rows.length, COLUMNS.length).setValues(rows);
  }
  return rows.length;
}

// The three functions below find something by name, or create it the first time.

function getFolder(parent, name) {
  const found = parent.getFoldersByName(name);
  while (found.hasNext()) {
    const folder = found.next();
    if (!folder.isTrashed()) return folder;
  }
  return parent.createFolder(name);
}

function getSpreadsheet(folder, name) {
  const found = folder.getFilesByName(name);
  while (found.hasNext()) {
    const file = found.next();
    if (!file.isTrashed() && file.getMimeType() === 'application/vnd.google-apps.spreadsheet') {
      return SpreadsheetApp.openById(file.getId());
    }
  }
  const created = SpreadsheetApp.create(name);
  DriveApp.getFileById(created.getId()).moveTo(folder);
  return created;
}

function getTab(file, name) {
  const title = name.slice(0, 100); // the longest name Google allows
  const sheets = file.getSheets();
  let sheet = sheets.find(s => s.getName().toLowerCase() === title.toLowerCase());
  if (!sheet) {
    // A new spreadsheet starts with one empty tab; use that one first.
    const isNew = sheets.length === 1 && sheets[0].getLastRow() === 0;
    sheet = isNew ? sheets[0].setName(title) : file.insertSheet(title, sheets.length);
  }
  // Write the titles (also picks up newly added columns).
  sheet.getRange(1, 1, 1, COLUMNS.length).setValues([COLUMNS.map(c => c[0])]).setFontWeight('bold');
  sheet.setFrozenRows(1);
  return sheet;
}

function checkToken() {
  if (TOKEN === 'CHANGE-ME' || TOKEN.length < 12) {
    throw new Error('Set TOKEN at the top of the script to a secret of at least 12 characters');
  }
}

// "coffee shop" and "COFFEE SHOP" both use the folder "Coffee Shop".
function titleCase(text) {
  return text.trim().toLowerCase().replace(/(^|\s)\S/g, letter => letter.toUpperCase());
}

// Converts one value into something safe for a cell.
function toCell(value) {
  if (typeof value === 'number') return value;
  if (Array.isArray(value)) value = value.join(', ');
  if (!value) return '';
  // A leading apostrophe makes Sheets keep the value as plain text. Without it,
  // = + - @ could run as a formula and postal codes like 02108 would lose the 0.
  return /^([=+\-@]|\d+$)/.test(value) ? "'" + value : value;
}

// Sends a JSON answer back to the scraper.
function reply(obj) {
  return ContentService.createTextOutput(JSON.stringify(obj))
    .setMimeType(ContentService.MimeType.JSON);
}
