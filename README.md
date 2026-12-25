# punch

A small RPN (Reverse Polish Notation) REPL and scripting language written in Go.

```
[00000]                                ⯈ 2 3 + 4 *
[00001]                      20.000000 ⯈
```

## Features

- Numbers, strings, booleans, arrays, dictionaries and code blocks
- Variables and user-defined words, with docstrings
- `map`, `filter`, `reduce`, `while` and other control words
- Line editing, history and Tab completion
- A stack and variables that persist between sessions
- Safe lines: if a line fails, the stack and variables are rolled back

## Build

You need Go 1.21 or later. `make` and `git` are used to stamp the version.

```sh
go get github.com/ncruces/go-sqlite3@v0.16.3 github.com/tetratelabs/wazero@v1.7.3
go mod tidy   # once: fetches the SQLite driver
make          # builds ./punch
make install  # installs into your Go bin directory
make test     # runs the tests
```

The version has the form `vN.n-abcdef`: major version, number of git commits and short commit hash. A plain `go build` reports `v0.0-dev`. Inside punch, the `version` word pushes it on the stack as a string.

## Usage

```sh
punch                      # start the REPL
punch script.rpn         # run a script and exit
punch -i script.rpn      # run a script, then start the REPL
punch -no-state            # don't load or save the session
punch -version             # print the version
```

Running scripts without `-i` neither loads nor saves the session.

Starting the REPL shows a banner with the version:

```
                        _
 _ __  _   _ _ __   ___| |__
| '_ \| | | | '_ \ / __| '_ \
| |_) | |_| | | | | (__| | | |
| .__/ \__,_|_| |_|\___|_| |_|
|_| © JPL 2027 - v0.7-4256fa

Punch, a RPN REPL.
Type 'help' for words, Tab to complete, Ctrl+D or 'exit' to quit.
```

When you leave the REPL, punch prints a closing line with the version and the project address:

```
 ⛃ Punch v0.7-4256fa - https://github.com/jplozf/punch
```

## The stack

Values are pushed on the stack, and words consume them. The prompt shows the stack depth, the top value and your input:

```
[00000]                                ⯈ 1.25
[00001]                       1.250000 ⯈ 355
[00002]                     355.000000 ⯈ 113
[00003]                     113.000000 ⯈ /
[00002]                       3.141593 ⯈ dummy
[E0001] Unrecognized command
[00002]                       3.141593 ⯈
```

Numbers in the prompt have 6 decimals. `3 decimals` changes that to 3, `0 decimals` rounds to whole numbers, and `-1 decimals` shows as many as the number needs. `decimals?` pushes the current setting. The choice is saved with your session. It only affects the prompt: `print`, `.s` and `show` always give the exact value.

The top value is shown in a field of fixed width (30 characters), so the input always starts at the same column. A value that does not fit is cut and ends with `…`. `n fieldwidth` changes the width (12 to 100), and `fieldwidth?` pushes it; the choice is saved with your session. `show` prints the top value in full, wrapped to the terminal width, and leaves it on the stack. Use `.s` to list the whole stack. The output of `help`, `see`, `show`, `.s`, `vars`, `imports` and `dir` is shown in yellow. Colors are used on a terminal only; set `NO_COLOR` to turn them off.

| Code | Error |
|---|---|
| E0001 | Unrecognized command |
| E0002 | Stack underflow |
| E0003 | Wrong type of argument |
| E0004 | Bad value, such as division by zero |
| E0005 | Unknown or reserved name |
| E0006 | Syntax |
| E0007 | File |
| E0008 | Limit exceeded |
| E0009 | Interrupted |
| E0010 | Database error |
| E0099 | Other |

A line stays open (`[.....]` prompt) until its quotes, `{ }` and `[ ]` are balanced. `#` starts a comment.

## Examples

```
# Arithmetic
3 4 + 2 *                               # 14
pi 2 *                                  # 6.283185307179586

# Arrays
[ 1 2 3 4 ] { dup * } map               # [ 1 4 9 16 ]
1 11 range { 2 mod 0 == } filter        # [ 2 4 6 8 10 ]
[ 1 2 3 4 ] 0 { + } reduce              # 10

# Conditions and loops
7 0 > { "positive" println } if         # prints positive
1 { dup 100 < } { 2 * } while           # 128

# Dictionaries
{:} "name" "punch" dset "name" dget     # "punch"

# Strings
"world" "hello, %v!" format println     # prints hello, world!
```

## Integers, binary and hexadecimal

Plain numbers are 64-bit floats. A number written with a prefix is an exact 64-bit integer:

```
0d42                                    # decimal integer 42
0b1010_0101                             # binary, 165 (an _ may separate digits)
0xDEAD_BEEF                             # hexadecimal, 3735928559
-0x10                                   # -16: the sign goes before the prefix
```

Integers go from -9223372036854775808 to 9223372036854775807. A malformed literal such as `0b102` or `0xZZ` is a syntax error (`E0006`), not an unknown word.

An integer is also a number, so every word that takes a number takes an integer. When both operands of `+`, `-`, `*`, `mod` and `pow` are integers the result is an exact integer, even beyond 2^53 where floats start to round, and an overflow is an error instead of a silent wrap-around:

```
0d9007199254740993 0d1 +                # 9007199254740994, exact
0x7FFFFFFFFFFFFFFF 0d1 +                # E0004: integer overflow
0d2 0d62 pow                            # 4611686018427387904
```

**An integer combined with a plain number gives a float**, as does `/`, which always divides as floats. So write both operands as integers to stay exact: `0x7FFFFFFFFFFFFFFF 1 +` is a float, `... 0d1 +` is not. Comparing is exact too, and `0d5 5 ==` is true.

| Word | What it does |
|---|---|
| `>int` | `3.7 >int` is the integer 3 (the decimals are cut off); also reads strings such as `"0x2A"` |
| `>float` | turns an integer into a float |
| `>hex`, `>bin` | a whole number as text: `255 >hex` is `"0xFF"`, `10 >bin` is `"0b1010"` |
| `>num` | also reads prefixed strings: `"0xFF" >num` is the integer 255 |
| `div` | integer division, `0d17 0d5 div` is 3; `mod` gives the rest, with the sign of the first number |
| `band`, `bor`, `bxor`, `bnot` | bitwise and, or, exclusive or, not |
| `shl`, `shr` | shift by 0 to 63 bits; `shr` keeps the sign, and `shl` is an error if bits would be lost |
| `base` | `16 base` shows integers in the prompt in hexadecimal, `2 base` in binary, `10 base` as usual; `base?` pushes the current base |

The bitwise words, `div` and `>hex` also accept floats that are whole numbers, and always give integers. `base` only changes the prompt, like `decimals`, and is saved with your session. Floats are always shown in decimal, and `show`, `print` and `.s` always write integers in decimal. Integers are saved exactly with your session and written exactly by `>json` and `write-json`, and they are passed to SQLite as integers. Reading a number back from JSON or a database gives a float.

## Clearing and restarting

`cls` clears the screen but keeps the line you just typed, with its prompt, at the top, so you still see where you were; the new prompt appears just below it. The terminal's scrollback is kept, and nothing is printed when the output goes to a file or a pipe.

`reset` quits punch and starts it again in the same terminal, with the same command-line arguments. Your stack and variables are saved first and restored, as after any quit and relaunch, but `init.rpn` and the libraries it imports are read again. It is the quick way to pick up a library you have just changed with `edit`, or a new build of punch itself: `reset` starts the program file as it is on disk now. It only works at the REPL, and with `-no-state` the new session starts empty.

## Asking questions

`prompt` asks the user for a line of text and keeps it in a variable:

```
[00000]                                ⯈ "Which city?" 'city prompt
[INPUT]                    Which city? : Paris
[00000]                                ⯈ now city place sunrise time
[00001]                       "08:39:27" ⯈
```

The question takes the place of the top value and the depth, and a colon replaces the arrow. The answer is always a string, exactly as typed: use `>num` to turn it into a number. Ctrl+C or Ctrl+D cancels the question and leaves the stack and variables as they were. Answers are not added to the command history. When a script runs without the REPL, the question is printed and the answer is read from standard input.

## Types

`type` replaces the top item with the name of its type. Use `dup type` to keep the item.

```
3.5 type                                # "float"
0x2A type                               # "integer"
"hi" type                               # "string"
1 2 < type                              # "boolean"
{ dup * } type                          # "code"
[ 1 2 ] type                            # "array"
{:} type                                # "dict"
'x type                                 # "symbol"
```

A number is a float unless it is written with a `0d`, `0b` or `0x` prefix (see Integers above), so `3 type` is `"float"` and `0d3 type` is `"integer"`.

## Strings

```
"  Punch " trim upper                   # "PUNCH"
"a,b,c" "," split                       # [ "a" "b" "c" ]
[ 1 2 3 ] "-" join                      # "1-2-3"
"hello world" 0 5 substr                # "hello"
"42" >num 1 +                           # 43
```

`concat`, `len` and `format` work on strings too. Positions start at 0 and count characters; in `substr`, negative positions count from the end.

## Files and JSON

```
pwd                                     # "/home/me/work"
"~/projects" cd                         # ~ is your home directory
dir                                     # list the current directory
"." ls                                  # [ "main.go" "src/" ]
"build/tmp" mkdir                       # creates missing parents too
"a.txt" "backup.txt" cp                 # copies a file
"a.txt" "backups" cp                    # into the directory backups, if there is one
"draft.txt" "final.txt" mv              # renames or moves a file or directory
"config.json" exists?                   # true or false
"build/tmp/old.txt" rm                  # deletes a file
"build/tmp" rmdir                       # deletes an empty directory
"notes.rpn" edit                        # opens $VISUAL or $EDITOR
```

`rm` only deletes files and `rmdir` only empty directories, so nothing is ever deleted recursively. `cp` copies files, not directories, and keeps their permissions. It writes the copy beside the target and renames it into place, so an existing target is replaced only once the copy is complete, and a copy that fails or is stopped with Ctrl+C leaves nothing behind. `mv` renames or moves files and directories; between two file systems it copies and then deletes, which works for files only. For both, a target that is an existing directory receives the file inside it, and an existing file is replaced. `exists?` is true for files and directories, and follows links. `edit` falls back to `nano` and then `vi` if neither variable is set. Relative paths are relative to the current directory, which `cd` changes for this session only.

JSON files hold punch values directly:

```
{:} "name" "punch" dset "tags" [ "rpn" "go" ] dset
"config.json" write-json
"config.json" read-json "name" dget     # "punch"
"[1, 2.5, \"a\"]" json>                 # [ 1 2.5 "a" ]
[ 1 2 ] >json                           # "[1,2]"
```

Numbers, strings, booleans, arrays and dictionaries map to their JSON counterparts. JSON `null`, blocks and `NaN` or `Inf` can't be stored. These words are available to scripts and imported libraries too, so only import files you trust.

## File handles

For reading and writing files bit by bit, `fopen` opens a file and gives a handle, a number that you keep in a variable:

```
"notes.txt" "write" fopen 'f sto       # open for writing
f "first line" fwriteln                # write a line
f "second line" fwriteln
f fclose

"notes.txt" "read" fopen 'f sto        # open for reading
{ f feof? not } { f freadln println } while
f fclose
```

The mode is a string of keywords, separated by spaces:

| Keyword | Meaning |
|---|---|
| `read` | read an existing file (the default) |
| `write` | write; create the file, or empty it if it exists |
| `append` | write at the end; create the file if needed |
| `create` | write a new file; an error if it already exists |
| `update` | read and write an existing file, without emptying it |
| `text` | strings (the default) |
| `binary` | arrays of bytes |

`read` can be added to `write`, `append` or `create` to read and write: `"read append"`. Only one of `write`, `append`, `create` and `update` can be used, and `text` and `binary` exclude each other. These are keywords in the mode rather than words, because `append` already adds an item to an array.

| Word | What it does |
|---|---|
| `fopen` | `"path" "mode" fopen` gives a handle |
| `fclose` | closes the file |
| `fread` | `h n fread` reads `n` characters of a text file as a string, or `n` bytes of a binary file as an array; `-1` reads everything left. At the end you get an empty string or array |
| `freadln` | reads one line of a text file, without its line end; it is an error at the end of the file, so test with `feof?` |
| `fwrite` | writes a string, or an array of bytes to a binary file |
| `fwriteln` | writes a string and a line end |
| `feof?` | true when nothing is left to read |
| `fseek`, `ftell`, `fsize` | move to a byte position counted from the start, tell the current position, and give the size |
| `fflush` | makes sure what was written has reached the disk |
| `handles` | lists the open files |

```
"photo.jpg" "read binary" fopen 'f sto
f 2 fread                              # [ 255 216 ] for a JPEG
f fsize                                # its size in bytes
f fclose
```

Text files are read as UTF-8; a byte that is not valid becomes `�`, so use `binary` for anything else. A text read of everything is limited to 64 MB and an array read to 1,000,000 bytes at a time, so copy big files in pieces, as in `{ src feof? not } { dst src 4096 fread fwrite } while`. At most 256 files can be open.

A handle only lives as long as the program: it is not saved with your session, and punch closes all files when it quits. Files are not affected when a line fails and is rolled back.

## SQLite databases

```
"places.db" db-open                     # an existing database file
"SELECT name, lat FROM places WHERE country = ?" [ "FR" ] db-query
                                        # [ { "lat": 48.8566, "name": "Paris" } ... ]
0 get "name" dget                       # "Paris"
"UPDATE places SET lat = ? WHERE name = ?" [ 48.86 "Paris" ] db-exec    # rows changed
```

One database is open at a time. `db-open` needs an existing file, so a typo never creates an empty database; `db-new` creates the file if it does not exist. `db-close` closes it, `db-path` pushes its path, and punch closes it when you quit.

- `db-query` returns an array with one dictionary per row, keyed by column name. Use `AS` to name computed columns. The result is limited to 100,000 rows: add `LIMIT`.
- `db-exec` runs `INSERT`, `UPDATE`, `DELETE`, `CREATE` and so on, and pushes the number of rows changed.
- Values go in the `[ ]` parameters, never into the SQL text: they replace the `?` marks in order. Numbers, strings and booleans are accepted (booleans become 1 and 0); whole numbers are stored as integers.
- A `NULL` column is left out of the row's dictionary, because punch has no null. Test for it with `has`. Integers and reals become floats, text becomes strings, a `DATETIME` column becomes a punch time, a `BLOB` becomes a hex string, and a `BOOLEAN` is 1 or 0, as SQLite stores it.
- Changes to the database are not undone when a line fails or by `undo`. For several changes that belong together, use `"BEGIN" db-exec`, then `"COMMIT" db-exec` or `"ROLLBACK" db-exec`.
- Ctrl+C stops a long query.

The SQLite driver is pure Go (SQLite compiled to WebAssembly), so no C compiler or system library is needed. It adds about 5 MB to the program, and nothing to the start-up time. The first database use in a while takes about 1.5 seconds, while the driver is prepared and saved in `~/.punch/cache`; after that it takes a few milliseconds. The driver version is pinned because newer ones require a much more recent Go.

### Observing sites

`places.rpn` keeps named sites in a `places` table and feeds them to `astro.rpn`. The sample database `places.db` holds 50 cities and observatories; their coordinates are approximate city-centre values, so check them if you need precision.

```
"places.db" db-open
"astro.rpn" import  "places.rpn" import
now "Paris" place sunrise time          # place pushes lat and lon, as sunrise expects
now "Mauna Kea%" place-find println     # [ "Mauna Kea Observatory" ]
"My garden" 48.7667 2.6667 place-add    # add your own site
places                                  # all the site names
```

`place`, `place-add`, `place-del`, `place-find` and `places` work with whichever database is open; `places-init` creates the table in a new one. Names are not case sensitive. `fail` stops a script with a message, as `place` does for an unknown site.

## Text screens

Menus and screens in the manner of Clipper and xBase: colors, text at a given place, boxes and bar menus with a message line. Rows and columns are counted from 0, as in Clipper. This is Clipper's menu program, written with punch words (it is in `menu_demo.rpn`; run it with `punch menu_demo.rpn`):

```
1 'nChoice sto                                   # LOCAL nChoice := 1
true 'running sto                                # the flag that EXIT will clear
"W+/B,N/W,,,W+/B" setcolor 'cOldColor sto        # LOCAL cOldColor := SETCOLOR(...)

{ running } {                                    # DO WHILE .T.
  scr-clear                                      # CLEAR
  1 2 "GESTION - MENU PRINCIPAL" say             # @ 1, 2 SAY ...
  3 4 "Clients"  "Consulter ou modifier les clients" menu-item    # @ 3, 4 PROMPT ... MESSAGE ...
  4 4 "Factures" "Saisie et edition des factures" menu-item
  5 4 "Quitter"  "Retour au systeme" menu-item
  nChoice menu 'nChoice sto                      # MENU TO nChoice

  nChoice 1 == { clients-screen } if             # DO CASE
  nChoice 3 == nChoice 0 == or { false 'running sto } if   # EXIT
} while                                          # ENDDO

cOldColor setcolor drop                          # SETCOLOR(cOldColor)
```

| Clipper | punch | What it does |
|---|---|---|
| `SETCOLOR("W+/B,N/W")` | `"W+/B,N/W" setcolor` | sets the colors and gives back the old setting; empty fields keep their value; `"" setcolor` only reads |
| `CLEAR` | `scr-clear` | paints the whole screen in the standard color (`clear` empties the stack, `cls` clears the REPL) |
| `@ r, c SAY "text"` | `r c "text" say` | writes text in the standard color |
| `@ t, l, b, r BOX` | `t l b r box`, `dbox` | a single-line or double-line box, its inside cleared |
| `@ r, c PROMPT "text" MESSAGE "..."` | `r c "text" "..." menu-item` | adds an item to the next menu |
| `MENU TO n` | `n menu` | runs the menu, starting on item `n`, and gives the choice from 1, or 0 for Esc; the items are used up |
| `SET MESSAGE TO r` | `r message-row` | the row of the messages; the last row by default, `-1` goes back to it |
| `MAXROW()`, `MAXCOL()` | `maxrow`, `maxcol` | the last row and column of the terminal |
| `INKEY(n)` | `n inkey` | a key, as its Clipper code; see below |

**Colors** are written as in Clipper: a foreground and a background, `W+/B` for bright white on blue. The letters are `N` black, `B` blue, `G` green, `BG` cyan, `R` red, `RB` magenta, `GR` brown (yellow with `+`) and `W` white. A `+` makes a color bright, and a `*` on the background makes it bright too. `setcolor` takes up to five colors separated by commas: standard (text and menu items), enhanced (the selected item), border, background and unselected. The default is `W/N,N/W,N,N,N/W`. With `NO_COLOR` set, no colors are used and the selected item is shown in inverse video.

**In a menu**, Up and Left go to the previous item and Down and Right to the next, going round at the ends. Home and PgUp go to the first item, End and PgDn to the last. Enter chooses, Esc gives 0. The first letter of an item chooses it at once, in capitals or not; if several items begin with the same letter, the letter moves on to the next of them. The message of the selected item is shown on the message row.

**`inkey`** waits for a key: `0 inkey` for ever, `2.5 inkey` for up to 2.5 seconds, `-1 inkey` not at all. It gives 0 if no key came. The codes are Clipper's: Enter 13, Esc 27, Tab 9, Backspace 8, Up 5, Down 24, Left 19, Right 4, Home 1, End 6, PgUp 18, PgDn 3, Ins 22, Del 7, Shift+Tab 271, F1 28, F2 -1 to F10 -9, F11 -40, F12 -41, and the character code for everything else. `chr` and `asc` turn a code into a character and back, as in Clipper. A key that does not exist for the terminal gives 0.

While a program waits for keys, the terminal gives them one by one without echo; the REPL puts it back as soon as the line has run. Ctrl+C still stops the program: at a menu it ends the line with `interrupted`, and a script stuck waiting for typed input quits with a second Ctrl+C. The words work on Linux, macOS and the BSDs, and need a terminal: `menu` and `inkey` give an error (`E0007`) otherwise, while `say`, `box` and `scr-clear` print nothing when the output goes to a file. On Windows the program builds, but these words are not supported.

## Fields and forms

Data entry in the manner of Clipper's `GET` and `READ`. `field` binds a variable to a place on the screen, `read-fields` lets the user fill in all the fields, and the variables hold what was typed. (punch already has a `get` word for arrays, so the Clipper name is not used.) `form_demo.rpn` is a complete example, which you can run with `punch form_demo.rpn`:

```
┌──────────────────────────────────────────────────┐
│                                                  │
│  Nom           JEAN DUPONT                       │
│                                                  │
│  Telephone     (   )    -                        │
│                                                  │
│  Age           0                                 │
│                                                  │
│  Actif         Y                                 │
│                                                  │
│  Solde         0.00                              │
└──────────────────────────────────────────────────┘
```

```
"" 'name sto   0 'age sto                       # the variables, with a first value
5 4 "Nom" say
5 18 'name 30 field "@!" field-picture          # @ 5,18 GET name PICTURE "@!"
  { name len 0 > } "A name is required" field-valid     # VALID
  "The name of the customer" field-hint
9 4 "Age" say
9 18 'age 3 field "999" field-picture
  { age 17 > } "The customer must be of age" field-valid
read-fields                                     # READ: true if accepted, false after Esc
```

| Word | What it does |
|---|---|
| `field` | `row col 'var width field` adds a field that edits the variable. A string, a number and a boolean can be edited, and the variable has to exist |
| `field-picture` | sets the picture of the field just added |
| `field-valid` | `{ block } "message" field-valid`: the block has to leave `true` or the user stays in the field and sees the message |
| `field-when` | `{ block } field-when`: the field can only be entered when the block leaves `true` |
| `field-hint` | the text shown on the message row (`message-row`, as for menus) while the field is current |
| `read-fields` | edits the fields added so far and uses them up; gives `true` if accepted, or `false` if the user pressed Esc, in which case every variable is back as it was |

**Pictures.** `"@!"` makes capitals. A template says what can be typed in each place, and it must be as long as the field: `9` a digit, `#` a digit, space or sign, `A` a letter, `N` a letter or digit, `X` anything, `!` anything in capitals, `L` T, F, Y or N, and any other character is a literal that stays in place and is skipped by the cursor, as the parentheses of `"(999) 999-9999"`. A function and a template can be written together: `"@! AA-999"`. For a number, `"999.99"` limits the digits before and after the point, and shows the decimals. For a boolean, `"Y"` shows Y and N instead of T and F; a boolean field is always one character wide. The text of a field with a template contains its literals.

**Keys.**

| Key | What it does |
|---|---|
| Enter | accepts the field and goes to the next one; on the last field it ends the form |
| Tab, Down | the same, but on the last field it goes back to the first |
| Shift+Tab, Up | goes to the previous field, without checking this one |
| Ctrl+W, PgUp, PgDn | ends the form at once |
| Esc | abandons the form |
| Left, Right, Home, End | move in the field |
| Backspace, Del | delete a character |
| Ctrl+Y, Ctrl+U | delete to the end of the field, undo what was typed in this field |
| Ins | switches between inserting and overwriting (inserting is the default) |
| Y, N, T, F, space | in a boolean field |

**How it works.**
- The variable is changed as the user leaves each field, so the blocks of `field-valid` and `field-when` see the new values. A `field-valid` block is run when leaving a field forward; ending the form checks all the fields again, as one may have been left with Up, and brings the user back to the first one that is wrong.
- A block can change other variables, such as a total: the fields that show them are redrawn at once. A `field-when` block is run each time the field is reached; if no field can be entered, `read-fields` ends at once.
- A number field is edited as text. The first key typed replaces the number, as in Clipper, unless the cursor was moved first. Text that is not a number (a lone `-`) is refused with a message. An integer stays an integer if the new value is whole.
- When a field is full, typing is refused (with a beep); Left goes back onto the last character, and Backspace deletes it.
- The field being edited uses the second color of `setcolor` (enhanced), and the others the fifth (unselected). With `NO_COLOR` the current field is in inverse video and the others are underlined.
- A block must leave exactly one `true` or `false`, otherwise the form ends with an error. Ctrl+C ends it with `interrupted`, and the screen and the keyboard are put back as in a menu.
- There are no date fields (use a text field with `"9999-99-99"` and check it in a `field-valid` block), no scrolling fields, and no text areas.

## Sound

```
440 500 beep                            # 440 Hz for half a second
tone                                    # the HP-41 chime
```

`beep` takes a frequency in Hz (20 to 20000) and a duration in milliseconds (1 to 10000), and waits until the sound has finished. `tone` plays the four-note chime of the HP-41's `BEEP`, which is TONE 7, 5, 8 and 7: 629, 394, 788 and 629 Hz here. The notes ring out like small bells, and the volume is kept low on purpose.

punch writes the sound to a temporary WAV file and hands it to a player already on your system: `paplay`, `pw-play`, `aplay`, `play` (SoX), `ffplay` or `mpv` on Linux, `afplay` on macOS, or PowerShell on Windows. If none is found you get an `E0007` error. Set `PUNCH_PLAYER` to use another command, for example `PUNCH_PLAYER="aplay -q"`, or to `off` to silence punch, for example on a server.

## Date and time

A time is a number: seconds since 1970-01-01 UTC, so `+` and `-` work on it. Calendar words use your local time zone.

```
now datetime                            # current date and time
now 3600 + time                         # the time in one hour
today 30 add-days date                  # the date in 30 days
today "2027-01-01" >date days-between   # days until New Year 2027
"2027-01-01" >date weekday              # "Friday"
```

Use `add-days` rather than adding 86400, which drifts by an hour across a daylight saving change.

## Random numbers

```
rnd                                     # 0 <= x < 1
1 6 rnd-int                             # a die roll
0 5 range { drop 1 6 rnd-int } map      # five die rolls
```

## Variables and your own words

`sto` stores a value under a `'name`. Storing a block creates a new word:

```
{ dup * } 'square sto
'square "Square a number" doc
7 square                                # 49
'square rcl                             # { dup * }
'square see                             # show the definition, indented
'square help                            # show its documentation
'square del                             # remove it
```

`see` lays out long definitions in an indented, readable form, which you can paste back. Comments in a source file are not kept in a definition, so `see` can't show them.

`help` lists your own definitions too, grouped by the file they came from, and `'word help` names that file:

```
'abs help
abs  (user code)
  ( x -- |x| )
  Source: ~/.punch/math.rpn
  Definition: { dup 0 < { neg } if }
```

`see` shows the same source as a `# from` line above the definition.

Words defined by a file loaded with `import` are remembered, even between sessions, so you can drop a whole library at once:

```
"math.rpn" import
"math.rpn" forget                       # removes every word math.rpn defined
imports                                 # list the imported files
```

Typing an `import` prints a confirmation such as `Imported 25 definitions from ~/.punch/math.rpn`. Imports made by a script, including the ones in `init.rpn`, are silent.

`imports` shows each file with the number of words it still defines:

```
    25  ~/.punch/math.rpn
    50  ~/.punch/astro.rpn
```

A file whose words have all been forgotten or redefined no longer appears.

A word you redefine or `del` by hand is no longer tied to its file, so `forget` leaves your version alone. `undo` brings forgotten words back. If two imported files share a name, give enough of the path to tell them apart.

Built-in words can't be redefined, except `pi`, `e` and the functions `tan`, `asin`, `acos`, `atan`, `atan2`, `exp`, `ln`, `log` and `log2`, and the random, string, time, file and sound words: your definition takes priority.

## Math library

`math.rpn` adds `square`, `cube`, `neg`, `inv`, `abs`, `max`, `min`, `floor`, `ceil`, `round`, `fact`, `stirling`, `fib`, `gcd`, `lcm`, `prime?`, `sum`, `product`, `mean`, `hypot`, `deg>rad`, `rad>deg`, `sinh`, `cosh`, `tanh` and `roots`.

To load it at every start, copy it to `~/.punch/` and add this line to `~/.punch/init.rpn`:

```
"math.rpn" import
```

## Complex numbers

`complex.rpn` adds complex numbers. A complex number is a single item on the stack, the array `[ re im ]`, so it can be stored, passed around and shown like any other value. Load it with `"complex.rpn" import`.

```
3 4 cplx                                # [ 3 4 ] is 3+4i
3 4 cplx 1 2 cplx c* c>str              # "-5+10i"
3 4 cplx cabs                           # 5
ci ci c*                                # [ -1 0 ]
-4 r>c csqrt c>str                      # "0+2i"
1 1 cplx 8 cpowi c>str                  # "16+0i"
1 2 5 cquad c>str println c>str println # -1-2i and -1+2i, the roots of x^2+2x+5
0 pi cplx cexp                          # -1, up to a rounding error of 1e-16
```

| Group | Words |
|---|---|
| Building | `cplx` `cre` `cim` `r>c` `ci` |
| Arithmetic | `c+` `c-` `c*` `c/` `cneg` `cconj` `cinv` |
| Magnitude and angle | `cabs` `carg` `c>polar` `polar>c` |
| Functions | `cexp` `cln` `csqrt` `cpow` `cpowi` `csin` `ccos` `ctan` |
| Equations and text | `cquad` `c>str` |

Angles are in radians, and `csqrt`, `cln` and `cpow` return the principal value. `cpowi` raises to a whole-number power by repeated multiplication, so `1 1 cplx 2 cpowi` is exactly `[ 0 2 ]`; `cpow` takes a complex exponent, and uses `cpowi` by itself when the exponent is a small whole number. `cquad` finds both roots of a quadratic, real or not. Dividing by zero, or taking the logarithm of zero, is an error, and `==` compares two complex numbers.

The results were checked against Go's `math/cmplx` on random values.

## Units and sexagesimal angles

`units.rpn` converts between units, and between decimal and sexagesimal angles and times. Load it with `"units.rpn" import`.

```
12.5822 deg>dms                         # 12 34 55.92
12 34 55.92 dms>deg                     # 12.5822
12.5822 2 deg>dms$                      # "12°34'55.92\"" (2 decimals of seconds)
5.5 0 h>hms$                            # "5h30m00s"
"12:34:55.92" dms$>deg                  # 12.5822
18.6 h>deg                              # 279, hours of right ascension to degrees
100 "C" "F" convert                     # 212
60 "mph" "km/h" convert                 # 96.56064
1 "pc" "ly" convert                     # 3.2615637771674
```

| Word | What it does |
|---|---|
| `dms>deg`, `deg>dms` | degrees, minutes, seconds to decimal degrees and back |
| `hms>h`, `h>hms` | the same for hours, minutes, seconds |
| `h>deg`, `deg>h` | hours to degrees (times 15) and back |
| `deg>dms$`, `h>hms$` | as text: `deg n deg>dms$`, with `n` decimals of seconds (0 to 9) |
| `dms$>deg`, `hms$>h` | text to a decimal number |
| `convert` | `value "from" "to" convert` |
| `units` | lists the units that `convert` knows |

**Signs.** The sign belongs to the first part that is not zero: `-0.5 deg>dms` is `0 -30 0`, and `0 -30 0 dms>deg` is `-0.5`. Minutes and seconds are never negative in the output. The splitting is done in whole billionths of a second, so there is no floating-point noise in the seconds, and a value just short of the next minute or degree carries over properly, in numbers and in text.

**Text.** `dms$>deg` reads `12°34'55.92"`, `12d34m55.92s`, `12h34m55.92s`, `12:34:55.92`, `12 34 55.92`, and shorter forms such as `12:30`, `12.5` or `-0:30`. It needs a decimal point, not a decimal comma.

**Units.** `convert` works on units of the same kind, and says so when they are not: `cannot convert length to mass`. Names are case sensitive, so `"MB"` and `"mb"` differ, and an unknown name gives `unknown unit: xyz`. Run `units` for the full list:

| Kind | Units |
|---|---|
| angle | `deg` (or `°`) `rad` `grad` `turn` `arcmin` (or `'`) `arcsec` (or `"`) `mas` |
| length | `m` `km` `cm` `mm` `um` `nm` `pm` `in` `ft` `yd` `mi` `nmi` `au` `ly` `pc` |
| mass | `kg` `g` `mg` `ug` `t` `lb` `oz` `st` `ct` |
| time | `s` `ms` `us` `ns` `min` `h` `d` `wk` `yr` |
| area, volume | `m2` `cm2` `mm2` `km2` `ha` `in2` `ft2` `yd2` `ac` `mi2`, `m3` `L` `mL` `cm3` `in3` `ft3` `gal` `qt` `pt` `cup` `floz` `tbsp` `tsp` `igal` |
| speed | `m/s` `km/h` `mph` `kn` `ft/s` `c` |
| pressure | `Pa` `hPa` `kPa` `MPa` `bar` `mbar` `atm` `mmHg` `torr` `psi` `inHg` |
| energy, power, force | `J` `kJ` `MJ` `cal` `kcal` `Wh` `kWh` `eV` `BTU` `erg`, `W` `kW` `MW` `hp` `PS` `BTU/h`, `N` `kN` `lbf` `kgf` `dyn` |
| frequency, data | `Hz` `kHz` `MHz` `GHz` `rpm`, `B` `kB` `MB` `GB` `TB` `KiB` `MiB` `GiB` `TiB` `bit` |
| temperature | `K` `C` (or `degC`) `F` (or `degF`) `R` |

Results are rounded to 14 significant digits, which removes floating-point noise: `100 "C" "F" convert` is exactly `212`, not `212.00000000000006`. A few definitions are worth knowing. The year is the Julian year of 365.25 days, the gallon and its relatives are the US ones (`igal` is the imperial gallon), `cal` is the thermochemical calorie (4.184 J), `BTU` is the International Table BTU (1055.05585262 J), `inHg` is 25.4 mmHg, `hp` is the mechanical horsepower and the parsec is the IAU 2015 value, 648000/π astronomical units. I compared every pair of units of the same kind with the Python library `pint`: apart from the BTU and the parsec, which `pint` defines differently, all 2,300 conversions agree to 12 digits.

## Astronomy library

`astro.rpn` covers the Sun, the Moon, rise and set times, phases, seasons and coordinates. Load it like `math.rpn`, with `"astro.rpn" import`.

Times are as returned by `now` or `>date`. Latitude and longitude are in degrees, north and east positive. Azimuth is measured from north through east.

```
today 48.77 2.67 sunrise time           # sunrise today near Paris
now 48.77 2.67 moon-altaz               # Moon altitude and azimuth
now moon-name                           # current phase
now next-full datetime                  # next full Moon
2027 0 season datetime                  # March equinox
now sun-radec swap deg>hms println deg>dms println
```

Accuracy compared with PyEphem, for 2000 to 2044:

| Result | Typical worst error |
|---|---|
| Sun position | 0.02° |
| Moon position | 0.3° |
| Sunrise and sunset (latitudes below 60°) | a few seconds against the same horizon model; real refraction adds about a minute |
| New and full Moon | 25 minutes |
| Equinoxes and solstices | 15 minutes |

Where the Sun doesn't rise or set that day, `sunrise` and `sunset` report an `acos` error. Run `vars` to list every word with its stack effect.

## Words

Stack effects read `( before -- after )`. Run `help` in the REPL for details.

| Category | Words |
|---|---|
| Math | `+` `-` `*` `/` `mod` `pow` `sqrt` `sin` `cos` `div` `band` `bor` `bxor` `bnot` `shl` `shr` `>int` `>float` `>hex` `>bin` `tan` `asin` `acos` `atan` `atan2` `exp` `ln` `log` `log2` `pi` `e` `rnd` `rnd-int` |
| Logic | `<` `<=` `>` `>=` `==` `!=` `and` `or` `not` `true` `false` |
| Stack | `.s` `show` `dup` `drop` `swap` `over` `rot` `pick` `depth` `clear` |
| Data | `type` `concat` `len` `get` `set` `append` `head` `tail` `range` `dict` `dget` `dset` `has` `keys` |
| Strings | `chr` `asc` `upper` `lower` `trim` `reverse` `split` `join` `replace` `contains` `starts` `ends` `find` `substr` `repeat` `>str` `>num` |
| Time | `now` `today` `year` `month` `day` `hour` `minute` `second` `weekday` `date` `time` `datetime` `>date` `add-days` `days-between` |
| Files | `pwd` `cd` `dir` `ls` `mkdir` `cp` `mv` `rm` `rmdir` `exists?` `edit` `write-json` `read-json` `>json` `json>` |
| File handles | `fopen` `fclose` `fread` `freadln` `fwrite` `fwriteln` `feof?` `fseek` `ftell` `fsize` `fflush` `handles` |
| Sound | `beep` `tone` |
| Text screens | `setcolor` `scr-clear` `say` `box` `dbox` `maxrow` `maxcol` `menu-item` `menu` `message-row` `inkey` `field` `field-picture` `field-valid` `field-when` `field-hint` `read-fields` |
| Database | `db-open` `db-new` `db-close` `db-path` `db-query` `db-exec` |
| Control | `exec` `if` `ifelse` `times` `while` `each` `map` `filter` `reduce` |
| System | `sto` `rcl` `prompt` `fail` `base` `base?` `cls` `reset` `see` `del` `imports` `forget` `doc` `vars` `print` `println` `format` `import` `help` `undo` `decimals` `decimals?` `fieldwidth` `fieldwidth?` `version` `exit` `quit` `bye` |

Angles are in radians. To convert from degrees: `pi * 180 /`. `log` is base 10.

## Keys

| Key | Action |
|---|---|
| Tab | Complete a word or variable name |
| Ctrl+C | Stop a running program, cancel an unfinished line, or quit on an empty prompt |
| Ctrl+D | Quit |

## Files

Everything lives in `~/.punch/`:

| File | Contents |
|---|---|
| `init.rpn` | Script run at every start |
| `state.json` | Saved stack, variables and docstrings |
| `history` | Command history |

Use `init.rpn` for definitions. An older `init.punch` is still read if there is no `init.rpn`. Anything it leaves on the stack is added again at every start.

## Limitations

- `undo` must be alone on its line, and only covers the current session. It can't take back printed output.
- Recursion is limited to 10,000 levels and `range` to 10,000,000 elements.
- Two REPLs running at once overwrite each other's saved state.
- Non-empty dictionaries have no literal syntax: build them with `dset`.

## Third-party code

punch uses [chzyer/readline](https://github.com/chzyer/readline) (MIT) for line editing, [ncruces/go-sqlite3](https://github.com/ncruces/go-sqlite3) (MIT) with [wazero](https://github.com/tetratelabs/wazero) (Apache 2.0) to run SQLite, which is in the public domain, and [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) (BSD) for the terminal.

## License

punch is released under the MIT License. See [`LICENSE`](mit.md) file.
