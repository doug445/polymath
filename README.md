<h1 align="center"><a href="https://doug445.github.io/polymath/"><img src="docs/logo.png" width="640" alt="Polymath"></a></h1>

<p align="center">
  <a href="https://github.com/doug445/polymath/actions/workflows/test.yml"><img src="https://github.com/doug445/polymath/actions/workflows/test.yml/badge.svg?branch=main" alt="Tests"></a>
  <a href="https://github.com/doug445/polymath/actions/workflows/lint.yml"><img src="https://github.com/doug445/polymath/actions/workflows/lint.yml/badge.svg?branch=main" alt="Lint"></a>
  <a href="https://github.com/doug445/polymath/releases/latest"><img src="https://img.shields.io/github/v/release/doug445/polymath" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-yellow.svg" alt="License: MIT"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/Free%20and%20open%20source-brightgreen.svg" alt="Free and open source"></a>
  <a href="#install"><img src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS%20%7C%20Linux-lightgrey.svg" alt="Platform: Windows, macOS, Linux"></a>
  <a href="#install"><img src="https://img.shields.io/badge/CPU-x86--64%20%7C%20ARM64-lightgrey.svg" alt="CPU: x86-64, ARM64"></a>
  <a href="#linux"><img src="https://img.shields.io/badge/shell-bash%20%7C%20zsh%20%7C%20fish-4EAA25.svg" alt="Shell: bash, zsh, fish"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27-00ADD8.svg" alt="Go 1.27"></a>
  <a href="#license"><img src="https://img.shields.io/badge/OTDB%20and%20OTQA%20questions-CC%20BY--SA%204.0-blue.svg" alt="Questions: CC BY-SA 4.0 in part"></a>
  <a href="#music"><img src="https://img.shields.io/badge/music-CC0%20(public%20domain)-ff4f9a.svg" alt="Music: CC0, public domain"></a>
</p>

Trivia for up to eight, over the internet, or for you alone, hard or easier. You click on your friend's name, they click on yours, and you play. It runs on Windows 11, macOS and Linux, and guests can also just use a browser.

**Contributors,** who wrote expansion packs for Polymath: *the first name here could be yours.* [How to get on this list](#expansion-packs)

![A question in Polymath](docs/question.png)

There are 41,282 questions in 53 categories. The host chooses between two kinds of game:

- **Hard trivia:** 5,478 questions, namely Polymath's own, the harder ones from Open Trivia DB, and the hard sports questions from OpenTriviaQA.
- **Easier trivia:** 35,804 questions, namely the easy ones from Open Trivia DB, OpenTriviaQA without its hard sports questions, and Polymath's own easier ones.

On top of that come five categories that Claude wrote, marked (Claude): Art & Music, Maltese Dogs, Movies, Sex and The 1980s. They have 144 questions for the hard game, and the 49 easiest are in the easier game too.

**Sports are in both.** The hard game has 1,812 sports questions for those who follow sports, and the easier game has 321 that most people have a chance at. We sorted them one by one. Both kinds of game start with a sports category on the board, and you can add the others: Sports (easier only), Sports (OTDB) and Sports (OTQA).

**US Government has 500 questions,** 250 for each kind of game: the Constitution, law, Congress, the president, departments and agencies, what the federal government does, the military, and history. Both kinds of game start with it on the board. It took the place of Politics in the hard game and of For Kids in the easier one, which you can still choose in the lobby.

They come from three places:

- **1,000 written for Polymath,** in nine categories: history, science, politics, art and music, literature, geography, ideas, sports, and US government. They are challenging, except for sports, which is easy on purpose and belongs to the easier game, and US government, which is in both. Every answer comes with a note on the why, and every question lists the source it was checked against. A new hard game starts with history, science, US government, art and music, literature, geography and ideas, and with Sports (OTDB).
- **4,481 from [Open Trivia DB](https://opentdb.com),** in 24 categories marked (OTDB), such as film, music, video games, mythology and computers. Its users wrote them, and rated how hard they are. They have no explanations, and we have not checked the answers.
- **35,801 from [OpenTriviaQA](https://github.com/uberspot/OpenTriviaQA),** in 20 categories marked (OTQA), such as animals, movies, television, religion and questions for kids. They have no explanations or ratings either, so except for sports, which we sorted, some are harder than you would expect. We have not checked the answers.

Questions that you add yourself, or have Claude write, are in both kinds of game.

## Install

Everything is on the [latest release](https://github.com/doug445/polymath/releases/latest) page.

### Windows 11

Download **`polymath-windows.exe`** and double-click it. That one file is the whole program: there is no installer and nothing else to install. It shows the game with Edge, which is part of Windows. Keep the file wherever you like, such as your games folder or the desktop.

It is not signed, so Windows may show "Windows protected your PC". Click **More info**, then **Run anyway**.

### macOS

For macOS 13 or newer, on Apple silicon and Intel.

1. Download **`polymath-macos.dmg`**, open it, and drag Polymath onto **Applications**.
2. Open Polymath. It is not signed with an Apple developer account, so the first time, macOS refuses. Click **Done**, not Move to Trash.
3. Open **System Settings > Privacy & Security**, scroll down, and click **Open Anyway** next to Polymath, then **Open**. After this, it opens normally.

The music needs macOS 15.4 or newer. Everything else works without.

To use Polymath from the terminal as well, and to read its manual with `man polymath`, paste this once. Updates keep it:

```sh
sudo mkdir -p /usr/local/bin /usr/local/share/man/man5 /usr/local/share/man/man6
sudo ln -sf /Applications/Polymath.app/Contents/Helpers/polymath /usr/local/bin/
sudo ln -sf /Applications/Polymath.app/Contents/Resources/man/man6/polymath.6 /usr/local/share/man/man6/
sudo ln -sf /Applications/Polymath.app/Contents/Resources/man/man5/polymath-questions.5 /usr/local/share/man/man5/
```

### Linux

This installs Polymath, or updates it:

```sh
curl -fsSL https://raw.githubusercontent.com/doug445/polymath/main/install.sh | sh
```

[The script](install.sh) finds out whether your computer is x86 or ARM (64-bit), downloads the right program, checks it, puts it in `~/.local/bin`, and adds it to your applications menu. It also installs the manual: `man polymath`, and `man polymath-questions` about question files of your own. It does not need root. If `polymath` would not work as a command yet, it adds that folder to your `PATH`.

The game looks best with Chromium, Chrome, Brave or Edge, where it gets a window of its own. Without them, it opens in your default browser.

To do it by hand, download `polymath-linux-x64` (x86) or `polymath-linux-arm64` (ARM), and run one of these:

```sh
install -Dm 755 ~/Downloads/polymath-linux-x64 ~/.local/bin/polymath     # x86
install -Dm 755 ~/Downloads/polymath-linux-arm64 ~/.local/bin/polymath   # ARM
```

The manual is in `polymath.6` and `polymath-questions.5`:

```sh
install -Dm 644 ~/Downloads/polymath.6 ~/.local/share/man/man6/polymath.6
install -Dm 644 ~/Downloads/polymath-questions.5 ~/.local/share/man/man5/polymath-questions.5
```

To uninstall, delete `~/.local/bin/polymath`, `~/.local/share/applications/polymath.desktop`, `~/.local/share/icons/hicolor/scalable/apps/polymath.svg`, `~/.local/share/man/man6/polymath.6` and `~/.local/share/man/man5/polymath-questions.5`.

## Play

Start Polymath from the menu, or on Linux type `polymath`. Then choose one of these:

- **Play alone:** no internet needed. `polymath solo` goes straight there.
- **Play with** a friend you have played with before. The button turns green when they have Polymath open.
- **Find my friend:** type the player name of somebody new.

**Both of you just click on each other.** Nobody has to host, and it does not matter who is first. If your friend has not clicked yet, but has Polymath open, they are told that you want to play and have to click only once. The two programs decide between them where the game runs. Whoever sees the button **Start the game** then clicks it.

**With somebody new,** one of you types the other's player name. They see your request, with a number that is the same on both screens, so you can check with each other that it is you. You do this only once: after that, you have a button for each other.

**There is a link too,** for friends who play in a browser. It is in the lobby, it is the same for every game, forever, and it works in the app and in any browser. If they open it before you are there, the start screen tells you that they are waiting.

You need no account, no open port and no firewall change.

**Every player can have a link of their own, for life.** It is your permanent link with their name at the end, such as `…/polymath/#YOURCODE/Ann`. It opens your game as Ann, with Ann's stats, on any computer and in any browser, and it can be pasted into the app too. If the game is still open on another computer, Ann's seat moves over, even in the middle of a round. To make one, type the name below the link in the lobby. Guests can also copy it themselves: they see their own link in the lobby, and the button **Copy my link** during a game.

**For three or more,** open **More ways to play** and choose **Host a game for several friends**. The others click on your name. Keep Polymath running while you play.

**If you host from another computer,** open **More ways to play** there and paste your own permanent link. From then on, your friends find you on both. Stats and added questions stay on the computer that the game runs on, unless you [copy the folder](#updating).

**To play alone,** choose **Play alone** on the start screen. While you wait for your friends, there is also a **Play alone** button in the lobby. If somebody arrives in the middle of your game, you are told, and they come in when you leave it.

**To quit** on Windows and Linux, close the console window that stays open next to the game, or press Ctrl+C in it. That is the program itself. While you host, closing only the game window leaves it running. On a Mac, there is just the game window: close it, or press Cmd+Q.

Without internet, `polymath -lan host` gives you a link for your own network. See `polymath -help` or `man polymath` for the rest.

## Updating

When there is a new version, the start screen says so. Click **Update now**: Polymath downloads it, checks it, and starts it in place of the old one. On Windows and Linux it even keeps its window. Nothing is installed until you click.

It asks GitHub for the number of the latest version when it starts, and every six hours after that. With `-lan`, it does not ask.

Version 2.2.0 and older cannot do this yet. For those, or if an update does not work, do it by hand:

- **Windows:** download the new `polymath-windows.exe` and replace the old one.
- **macOS:** download the new `.dmg`, drag Polymath onto **Applications**, and choose **Replace**. macOS asks for **Open Anyway** again.
- **Linux:** run the install command again.

Your stats and friends are kept, and nothing needs setting up again. Your key, saved friends, stats, settings and question packs are not in the program, but in a folder of their own that every version uses. To move to another computer, copy it there:

| | Polymath's folder |
|---|---|
| Windows | `%AppData%\polymath\` |
| macOS | `~/Library/Application Support/polymath/` |
| Linux | `~/.config/polymath/` |

## Rules

- You take turns choosing a category, and everybody answers the same question. Each category comes up equally often.
- There is no clock for picking. The host sets the time for each question: 20, 30 or 45 seconds, 1 minute, or no limit.
- A right answer is worth 100 points, plus up to 50 for speed, plus 50 if it was your pick and somebody else is playing. Without a time limit, speed earns nothing.
- Your first right answer in a category fills its wedge. All eight wedges add 200.
- Alone, you pick every category, so there are no points for your own pick. Your best score alone is kept apart from your best against a friend, and does not touch your wins and losses. Your other all-time stats count both.
- The highest score wins, and everybody below it loses. That counts for those who were there for at least half of the questions. A game that is ended early counts for nobody.
- A tip takes away two wrong answers. It costs 30 points, whether or not you then get it right.

Keys: `A` to `D` answer, `T` buys a tip, `Enter` goes on, `M` turns the sound effects off or on, `N` the music.

The game shows accuracy, average time, streaks, tips, your record and win/loss ratio, best score, and strong and weak areas, for this game and for all time. Every answer counts from the moment it is given, even if you never finish the game. The history is kept by name on the host's computer, so use the same name each time, and let the same person host if you want one history. It also remembers whether you want sound and music.

With more than two players, the others are shown in short: score, right answers, and wedges.

**If somebody leaves,** the game does not wait for long:

- If they lose the connection or close the window, the game goes on without them after 20 seconds.
- If they are connected but give no sign of life while the others wait, they are skipped after about a minute and a half. They get a warning first, and any key or mouse movement will do. The host can skip them at once with the **Skip** button.
- They can come back at any time and keep their score. What they missed does not count against them.
- The host can click **End the game** at any time to see the final stats. So can the last guest left. If the host leaves, the game is over, because it runs on the host's computer, but the guests still get the final stats.

## More questions

The host can search the categories in the lobby and choose which eight are in play. **Random categories** chooses eight at random, for the hard or the easier game, whichever you have selected. Categories that the players at the table have not had yet come up more often. Click it again for another eight.

### Written by Claude

Type a topic in the search field and click **Write a new category**, or type the name of an existing category to add to it. Claude writes the questions, checks facts with web search, and the game saves them for good. This takes a few minutes, and you can play meanwhile.

Claude writes in sets of 10, and each set is saved as soon as it is done. If the connection is lost, that set is tried once more. If it fails again, you keep the sets before it. You are normally billed for a set that was cut off, too.

It needs a one-time sign-in on the host's computer, and usage is billed to your Claude Console account:

```sh
ant auth login   # or set ANTHROPIC_API_KEY, ant CLI: https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart
```

Only the host can do this. The guest cannot spend your credit. Read through new packs if you care about accuracy, because Claude can be wrong.

### Shared between friends

When you play with the app, it swaps added questions with the host's app: each gets what the other has and saves it for good. This starts a few seconds after a guest joins and goes on while you play, so a category that Claude writes in the lobby reaches your friends too. If you delete a pack, it does not come back from them.

That goes for the packs you wrote yourself, too: your friends get them, and can share them with other friends in later games. They never go to Polymath by themselves. To get one into Polymath for everybody, [submit it](#contributing), and we check it first.

To turn this off, clear **Swap added questions with friends** on the start screen, or the same box under the categories in the lobby. A guest who plays in a browser gets no questions, because there is nowhere to save them.

### Claude's questions, for everybody

Did Claude write a good category for you? Tick **Send the categories that Claude writes for me to Polymath** in the lobby, below the box for sharing with friends. If you want to be thanked, enter your name, and your GitHub address or e-mail. Both are optional, and public.

When Claude is done, a button appears: **Send … to Polymath.** It copies the questions and opens a form on GitHub in your browser. Paste them into the empty box, and send the form. You need a free GitHub account. Nothing leaves your computer before that. The button is there until you quit Polymath, so send the questions on the same day.

We check every pack before it gets into the game. Those that pass come with a later version, in a category marked (Claude), and you receive credit in this README: the name that you entered goes into the [credits](#credits), for example "Ann, with Claude: Jazz". A pack needs at least 20 questions. This is only for questions that Claude wrote in the game. For your own, see [Contributing](#contributing).

### Written by you

**In a spreadsheet:** fill in [this template](https://github.com/doug445/polymath/raw/main/contribute/polymath-questions.ods) with LibreOffice, Excel or Google Sheets. It explains itself. Save it as OpenDocument (`.ods`) in the `questions` folder inside [Polymath's folder](#updating), and start the game again. If something is wrong with it, `polymath check FILE` says in which row.

Would others like your category too? [Send it in](#contributing).

**In a text file:** put it in the same folder. A new name makes a new category, and an existing name adds to that one. A category needs three questions to be playable. The right answer goes first; the game shuffles them.

```
# category: Jazz

Q: Which instrument did Charles Mingus play?
A: Double bass
- Trombone
- Drums
- Tenor saxophone
N: He also played piano, on the album 'Mingus Plays Piano'.
S: https://en.wikipedia.org/wiki/Charles_Mingus
```

Your questions are in both the hard and the easier game. To have some in only one of them, put `# level: hard` or `# level: easy` on a line of its own above them.

The `S:` line says where the facts come from. It is optional, and the game does not show it.

Found a wrong answer in the built-in questions, (OTDB) and (OTQA) ones included? They are in [`questions/`](questions). Please open an issue.

## Contributing

**Write a category, and play it with everybody.** You need no programming:

1. **Fill in [the spreadsheet template](https://github.com/doug445/polymath/raw/main/contribute/polymath-questions.ods).** One row is one question.
2. **Try it.** Put the file in your own `questions` folder and play it with friends.
3. **[Send it in](https://github.com/doug445/polymath/issues/new?template=questions.yml)** with the form on GitHub.

We check every question against its source. Those that pass come with the next version, and you are thanked by name below, in the notes of that version, and in the file with your questions. [CONTRIBUTING.md](CONTRIBUTING.md) has the details, and what makes a good question.

### Expansion packs

**Write a big pack, and your name goes on the list of contributors at the top of this page:**

| Your pack | Hard questions | or easier questions |
|---|---|---|
| **Expansion pack** | 200 or more | 400 or more |
| **Academic pack,** of very high quality, with citations and vetting | 100 or more | 200 or more |

- **At least 95% of the answers have to be right.** If fewer are, we tell you which ones are wrong. You can correct them, and then you are added.
- **You choose the category, or several.** Touchy subjects are fine in clinical or academic terms. The only things we do not take are racist, sexist or inflammatory.

[The details](CONTRIBUTING.md#expansion-packs) are in CONTRIBUTING.md. Smaller categories are just as welcome, and their authors are in the credits:

### Credits

These people wrote questions for Polymath:

- boblarkson, with Claude: Art & Music, Maltese Dogs, Movies, Sex, The 1980s

## How it works

It is one Go program with the interface built in. On a Mac, [a small app](mac/main.swift) around it provides the window. The host's copy runs the game and is the only one that knows the answers; the guests' windows get them at the reveal. 

Host and guests meet at public message services: [EMQX](https://www.emqx.com/en/mqtt/public-mqtt5-broker), [HiveMQ](https://www.hivemq.com/mqtt/public-mqtt-broker/) and [shiftr.io](https://www.shiftr.io), all at the same time. Any one of them is enough, so the game goes on when one fails. Each side only makes outgoing connections, and there is no address that could change. All messages are encrypted with a key made from the code in the host's link. The services see that computers exchange messages, but not the code, the names, or what is said. They are free, and nobody guarantees them; if one closes, a [list on the website](docs/relays.json) can name a new one to every Polymath. The code comes after the `#` in the link, so it is not sent to GitHub, which serves the page.

A request to join goes to a place that is named after the host's player name, so anybody who knows that name can ask. Only the host can say yes, and the code goes back encrypted for the one who asked.

The link carries a random code, which stays the same between games. Whoever has it can join you, under any name, so treat the link like a key. A name at the end only says who is coming. To stop old links from working, quit Polymath and delete `me.json` from [Polymath's folder](#updating). This also forgets your name and the friends you joined.

```sh
go test ./...   # tests
./build.sh      # the Windows and Linux downloads, into dist/
mac/build.sh    # the .dmg, only on a Mac
```

## Music

The sound effects are made by the game itself. The music is by these composers, who released it into the public domain ([CC0](https://creativecommons.org/publicdomain/zero/1.0/)). It is evened out in volume and compressed, and otherwise unchanged. Thank you!

- **Juhani Junkala:** "Level 1" and "Level 3" from [5 Chiptunes (Action)](https://opengameart.org/content/5-chiptunes-action), "Stage 1" and "Stage 2" from [4 Chiptunes (Adventure)](https://opengameart.org/content/4-chiptunes-adventure)
- **Skrjablin:** "Uptempo Chiptune", "Epics", "Shanty" and "Freddie the Spider Swamp Theme" from [6 genuinely C64 soundtracks](https://opengameart.org/content/6-genuinely-c64-soundtracks-released-as-public-domain-may-2017), and [Slow Melancholic Theme](https://opengameart.org/content/slow-melancholic-theme-c64-style)
- **nihilocrat:** [Slow Chiptune Theme](https://opengameart.org/content/slow-chiptune-theme)
- **johndekale:** [Forgotten Path](https://opengameart.org/content/forgotten-path)
- **HydroGene:** [Truth](https://opengameart.org/content/8-bit-truth)

Mixed in between are chiptune versions of old pieces that you may know from classic video games, or from rock and metal bands. Their composers died long ago, so the pieces belong to everybody. We made these versions for Polymath, from public domain scores of the [Mutopia Project](https://www.mutopiaproject.org), and they are CC0 too:

- **In the Hall of the Mountain King** by Edvard Grieg, as in *Manic Miner* (1983)
- **Toccata in D minor** by Johann Sebastian Bach, as in *Gyruss* (1983)
- **Für Elise** by Ludwig van Beethoven, as in *Phoenix* (1980) and in "Metal Heart" by Accept
- **Rondo alla Turca** by Wolfgang Amadeus Mozart, as in *Lemmings* (1991)
- **Bourrée in E minor** by Johann Sebastian Bach, as played by Jethro Tull
- **Fifth Symphony,** the beginning, by Ludwig van Beethoven, as in "Roll Over Beethoven" by the Electric Light Orchestra

## License

The program is under the MIT license. See [LICENSE](LICENSE).

The questions in `questions/otdb-*.txt` and `questions/otqa-*.txt` are not. They are under [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/), and those files stay under that license:

- **`otdb-*.txt`** come from [Open Trivia DB](https://opentdb.com), by its contributors. They were converted to Polymath's format, small errors in the punctuation were corrected, and dated and duplicate questions were left out.
- **`otqa-*.txt`** come from [OpenTriviaQA](https://github.com/uberspot/OpenTriviaQA), by its contributors. They were converted to Polymath's format. The apostrophes, quote marks and other signs that the texts had lost were put back in automatically, so a few may be wrong or missing. Questions that are long, dated, damaged or duplicate, have fewer than four answers, or offer only numbers to guess from were left out.
