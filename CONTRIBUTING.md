# Write questions for Polymath

Do you know a lot about trains, tennis or the Tudors? Write a category about it. If it passes our check, it comes with the next version of Polymath, for everybody, and your name goes in the [credits](README.md#credits). For [a big pack](#expansion-packs), it also goes on the list of contributors at the top of the README.

You need no programming, only a spreadsheet program: LibreOffice, Excel and Google Sheets all work.

## 1. Fill in the template

**[Download the template](https://github.com/doug445/polymath/raw/main/contribute/polymath-questions.ods)** and open it. Its first page explains everything, and the sheet "Example" shows how it looks when it is done.

- Put the name of your category and your own name at the top of the sheet "Questions".
- Write one question in each row: the question, the right answer, three wrong ones, a note, and the web page that proves it.
- Keep the format when you save: OpenDocument (`.ods`). In Google Sheets, choose **File > Download > OpenDocument**.

Twenty questions or more make a category worth choosing. You can also add to a category that exists: use its name.

## 2. Play it

Copy the file into the `questions` folder inside [Polymath's folder](README.md#updating), and start Polymath again. Your category is then in the lobby. Playing it with friends is the best way to find the questions that do not work.

If it does not show up, there is a mistake in the file. This tells you what to correct, and in which row:

```sh
polymath check polymath-questions.ods
```

## 3. Send it in

**[Open this form](https://github.com/doug445/polymath/issues/new?template=questions.yml)** and drag your file into it. You need a free GitHub account.

## Expansion packs

Whoever writes a big pack is named as a contributor at the top of [the README](README.md), the first thing that visitors see. There are two ways to get there:

| Your pack | Hard questions | or easier questions |
|---|---|---|
| **Expansion pack** | 200 or more | 400 or more |
| **Academic pack** | 100 or more | 200 or more |

**An academic pack** can be smaller because it is of very high quality:

- **Citations.** Every answer cites a source that a scholar would accept, such as a textbook, a paper or an official document. Put it in the column "Source": a link, or the author, title, year and page.
- **Vetting.** The questions were checked with care before you send them in. Say in the form who checked them, and how.

**At least 95% of the answers have to be right,** in both kinds of pack. We check them. If fewer are right, that is not the end: we tell you which ones are wrong, you correct them, and then you are added. Wrong answers are corrected or left out in any case.

A pack can be one category or several.

## Which subjects are welcome

Any that you like, as long as the questions are not racist, sexist or inflammatory. Everything else is fine. That includes touchy subjects such as sex, drugs, religion, war and crime: just use clinical or academic terms. This goes for packs of every size.

## What makes a good question

- **One right answer.** Nobody could defend one of the others, not even a pedant.
- **Three believable wrong ones,** of the same kind and about as long. The right answer should not stand out.
- **It stays true for years.** Avoid "current", "latest" and records that may fall.
- **In your own words.** Please do not copy questions from other games, books or websites. Facts are free, but the way somebody worded them is not.
- **A note that adds something.** The game shows it with the right answer.
- **A source** that says the answer is right, such as a Wikipedia article, a museum, an official website or a book.
- **The right level.** Easy: most people have a chance. Hard: you have to know the subject, or think. If you leave it empty, the question is in both kinds of game.

If an AI helped you, that is fine, but say so in the form, and check every answer yourself. They make mistakes that sound right.

**Did Claude write the whole category in the game?** Then do not use the spreadsheet or the form above, but the button in the lobby: [Claude's questions, for everybody](README.md#claudes-questions-for-everybody). The button is only for those. Your own questions always come through the steps on this page. Packs that Claude wrote are thanked for in the credits, but do not count as [expansion packs](#expansion-packs).

All packs arrive in one place, [the inbox](https://github.com/doug445/polymath/issues?q=is%3Aissue+is%3Aopen+label%3Apack), where you can also see how yours is doing.

## What happens then

1. We read every question and check it against its source. We may correct the wording or the level, or leave some out, and we tell you in the issue.
2. The questions that pass are added to Polymath and come with its next version.
3. You are thanked by name in the [credits](README.md#credits) in the README, in the notes of that version, and at the top of the file with your questions. For [a big pack](#expansion-packs), your name is also on the list of contributors at the top of the README. You choose the name, and you can stay anonymous.

By sending questions in, you confirm that you wrote them, and you agree that they are published under Polymath's [MIT license](LICENSE), like the rest of the game.

## Anything else

Found a wrong answer, or something that does not work? Please [open an issue](https://github.com/doug445/polymath/issues). Pull requests are welcome too; `go test ./...` has to pass. Only packs of questions always come through [the form](https://github.com/doug445/polymath/issues/new?template=questions.yml) and not as a pull request, so that they are all in one place.
