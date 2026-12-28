# Polymath

Hard trivia for two, over the internet, or for you alone. One of you hosts, the other joins with a link. It runs on Windows 11, macOS and Linux, and the guest can also just use a browser.

![A question in Polymath](docs/question.png)

There are 3,638 questions in 32 categories, from two places:

- **500 written for Polymath,** in eight categories: history, science, politics, art and music, literature, geography, ideas, and sports. They are challenging, except for sports, which is easy on purpose. Every answer comes with a note on the why, and every question lists the source it was checked against. A new game starts with these eight.
- **3,138 from [Open Trivia DB](https://opentdb.com),** in 24 categories marked (OTDB), such as film, music, video games, mythology and computers. Its users wrote them. They have no explanations, and we have not checked the answers. The easy ones are left out, except in sports.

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

### Linux

This installs Polymath, or updates it:

```sh
curl -fsSL https://raw.githubusercontent.com/doug445/polymath/main/install.sh | sh
```

[The script](install.sh) finds out whether your computer is x86 or ARM (64-bit), downloads the right program, checks it, puts it in `~/.local/bin`, and adds it to your applications menu. It does not need root. If `polymath` would not work as a command yet, it adds that folder to your `PATH`.

The game looks best with Chromium, Chrome, Brave or Edge, where it gets a window of its own. Without them, it opens in your default browser.

To do it by hand, download `polymath-linux-x64` (x86) or `polymath-linux-arm64` (ARM), and run one of these:

```sh
install -Dm 755 ~/Downloads/polymath-linux-x64 ~/.local/bin/polymath     # x86
install -Dm 755 ~/Downloads/polymath-linux-arm64 ~/.local/bin/polymath   # ARM
```

To uninstall, delete `~/.local/bin/polymath`, `~/.local/share/applications/polymath.desktop` and `~/.local/share/icons/hicolor/scalable/apps/polymath.svg`.

## Play

Start Polymath from the menu, or on Linux type `polymath`. Then choose one of these:

- **Play alone:** no internet needed. `polymath solo` goes straight there.
- **Host a game:** gives you a permanent link to send to a friend.
- **New player:** paste a link that a friend sent you.
- **Established player:** join a friend again, without a new link.

**To join,** open the link your friend sent you, or start the program, choose **New player**, and paste the link. Next time, choose **Established player** and click their name. You need nothing else: no account, no open port, no firewall change.

**To host,** start it, choose **Host a game**, and send your friend your permanent link. The first time, Polymath downloads `cloudflared`, Cloudflare's free tunnel helper, from Cloudflare's own release page and checks it. That needs no account either. Keep the program running while you play.

**The link is permanent.** It is the same for every game you host, so your friend needs it only once. They can bookmark it, or click **Join** with your name on it in the app, which remembers you. If you are not hosting yet, both wait for you. In the lobby, **Established player** gives you this link. **New link** gives you one for the current game only, in case the permanent one does not work.

**To play alone,** choose **Play alone** on the start screen. While you host and wait for your friend, there is also a **Play alone** button in the lobby. If they arrive in the middle of your game, you are told, and they come in when you leave it.

**To quit** on Windows and Linux, close the console window that stays open next to the game, or press Ctrl+C in it. That is the program itself. While you host, closing only the game window leaves it running. On a Mac, there is just the game window: close it, or press Cmd+Q.

On the same network, `polymath -lan host` needs no tunnel. See `polymath -help` for the rest.

## Updating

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

- You take turns choosing a category, and both answer the same question. Each category comes up equally often.
- Take as long as you like to pick. The host sets the time for each question: 20, 30 or 45 seconds, or no limit.
- A right answer is worth 100 points, plus up to 50 for speed, plus 50 if it was your pick. Without a time limit, speed earns nothing.
- Your first right answer in a category fills its wedge. All eight wedges add 200.
- Alone, you pick every category, so there are no points for your own pick. Your best score alone is kept apart from your best against a friend, and does not touch your wins and losses. Your other all-time stats count both.
- A tip takes away two wrong answers. It costs 30 points, whether or not you then get it right.

Keys: `A` to `D` answer, `T` buys a tip, `Enter` goes on, `M` turns the sound effects off or on, `N` the music.

The game shows accuracy, average time, streaks, tips, your record and win/loss ratio, best score, and strong and weak areas, for this game and for all time. Every answer counts from the moment it is given, even if you never finish the game. The history is kept by name on the host's computer, so use the same name each time, and let the same person host if you want one history. It also remembers whether you want sound and music.

If someone loses the connection, the game waits for them and goes on where it was.

## More questions

The host can search the categories in the lobby and choose which eight are in play.

### Written by Claude

Type a topic in the search field and click **Write a new category**, or type the name of an existing category to add to it. Claude writes the questions, checks facts with web search, and the game saves them for good. This takes a few minutes, and you can play meanwhile.

Claude writes in sets of 10, and each set is saved as soon as it is done. If the connection is lost, that set is tried once more. If it fails again, you keep the sets before it. You are normally billed for a set that was cut off, too.

It needs a one-time sign-in on the host's computer, and usage is billed to your Claude Console account:

```sh
ant auth login   # or set ANTHROPIC_API_KEY, ant CLI: https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart
```

Only the host can do this. The guest cannot spend your credit. Read through new packs if you care about accuracy, because Claude can be wrong.

### Shared between friends

When you play with the app on both sides, the two apps swap added questions: each gets what the other has and saves it for good. This starts a few seconds after the guest joins and goes on while you play, so a category that Claude writes in the lobby reaches your friend too. If you delete a pack, it does not come back from your friend.

To turn this off, clear **Swap added questions with friends** on the start screen, or the same box under the categories in the lobby. A guest who plays in a browser gets no questions, because there is nowhere to save them.

### Written by you

Put a text file in the `questions` folder inside [Polymath's folder](#updating) and start the game again. A new name makes a new category, and an existing name adds to that one. A category needs three questions to be playable. The right answer goes first; the game shuffles them.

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

The `S:` line says where the facts come from. It is optional, and the game does not show it.

Found a wrong answer in the built-in questions, (OTDB) ones included? They are in [`questions/`](questions). Please open an issue.

## How it works

It is one Go program with the interface built in. On a Mac, [a small app](mac/main.swift) around it provides the window. The host's copy runs the game and is the only one that knows the answers; the guest's window gets them at the reveal. The game listens only on the host's own computer (unless you use `-lan`), and `cloudflared` opens an outgoing tunnel that gives it a temporary public address. Traffic passes through Cloudflare. There is room for one guest.

The link carries a random code, which stays the same between games. Whoever has it can join you, so treat the link like a key. To stop old links from working, quit Polymath and delete `me.json` from [Polymath's folder](#updating). This also forgets your name and the friends you joined.

The tunnel's address is new each time. So that friends can find it, the host's copy leaves it at [ntfy.sh](https://ntfy.sh), a free public message service, and the guest's copy looks there. So does [the page](docs/join.js) that the permanent link opens, which GitHub serves; the code comes after the `#`, so it is not sent to GitHub. The address is encrypted with a key made from the code. The service sees that two computers use the same random mailbox, but not the address, the code, or your names. With `-lan`, nothing is sent there.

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

## License

The program is under the MIT license. See [LICENSE](LICENSE).

The questions in `questions/otdb-*.txt` are not. They come from [Open Trivia DB](https://opentdb.com), by its contributors, under [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/), and those files stay under that license. They were converted to Polymath's format, and easy, dated and duplicate questions were left out.
