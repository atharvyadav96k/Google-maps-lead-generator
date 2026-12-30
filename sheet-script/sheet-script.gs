// Paste this into Google Sheets: Extensions > Apps Script.

const TOKEN = ''; // must match your Go code
const TAB_NAME = 'Leads';

// Columns: [title in the sheet, JSON name from the Go Place struct].
// To add a column, add a line at the END.
const COLUMNS = [
  ['Maps Link', 'maps_link'], // keep first: used to detect duplicates
  ['Name', 'name'],
  ['Category', 'category'],
  ['Address', 'address'],
  ['Phone', 'phone'],
  ['Website', 'website'],
  ['Rating', 'rating'],
  ['Reviews', 'review_count'],
  ['Emails', 'emails'],
  ['Latitude', 'latitude'],
  ['Longitude', 'longitude'],
];

// Google runs this function when your Go program sends a POST request.
function doPost(e) {
  const lock = LockService.getScriptLock(); // one request at a time
  try {
    const data = JSON.parse(e.postData.contents);
    if (data.token !== TOKEN) return reply({ error: 'wrong token' });

    lock.waitLock(30000);

    const file = SpreadsheetApp.getActiveSpreadsheet();
    const sheet = file.getSheetByName(TAB_NAME) || file.insertSheet(TAB_NAME);

    // Write the titles (also picks up newly added columns).
    sheet.getRange(1, 1, 1, COLUMNS.length).setValues([COLUMNS.map(c => c[0])]);

    // Collect the links already saved in column A.
    const saved = new Set(sheet.getDataRange().getValues().map(row => row[0]));

    const rows = [];
    data.places.forEach(place => {
      if (saved.has(place.maps_link)) return; // skip duplicates
      saved.add(place.maps_link);
      rows.push(COLUMNS.map(c => toCell(place[c[1]])));
    });

    if (rows.length > 0) {
      sheet.getRange(sheet.getLastRow() + 1, 1, rows.length, COLUMNS.length).setValues(rows);
    }
    return reply({ added: rows.length });
  } catch (err) {
    return reply({ error: String(err) });
  } finally {
    lock.releaseLock();
  }
}

// Converts one value into something safe for a cell.
function toCell(value) {
  if (typeof value === 'number') return value;
  if (Array.isArray(value)) value = value.join(', ');
  if (!value) return '';
  // Text starting with = + - @ could run as a formula (or break "+91..." numbers).
  // A leading apostrophe makes Sheets keep it as plain text.
  return /^[=+\-@]/.test(value) ? "'" + value : value;
}

// Sends a JSON answer back to Go.
function reply(obj) {
  return ContentService.createTextOutput(JSON.stringify(obj))
    .setMimeType(ContentService.MimeType.JSON);
}