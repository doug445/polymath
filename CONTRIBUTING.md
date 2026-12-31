# Write questions for Polymath

Do you know a lot about trains, tennis or the Tudors? Write a category about it. If it passes our check, it comes with the next version of Polymath, for everybody, and your name goes in the [credits](README.md#credits).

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

## What makes a good question

- **One right answer.** Nobody could defend one of the others, not even a pedant.
- **Three believable wrong ones,** of the same kind and about as long. The right answer should not stand out.
- **It stays true for years.** Avoid "current", "latest" and records that may fall.
- **In your own words.** Please do not copy questions from other games, books or websites. Facts are free, but the way somebody worded them is not.
- **A note that adds something.** The game shows it with the right answer.
- **A source** that says the answer is right, such as a Wikipedia article, a museum or an official website.
- **The right level.** Easy: most people have a chance. Hard: you have to know the subject, or think. If you leave it empty, the question is in both kinds of game.

If an AI helped you, that is fine, but say so in the form, and check every answer yourself. They make mistakes that sound right.

## What happens then

1. We read every question and check it against its source. We may correct the wording or the level, or leave some out, and we tell you in the issue.
2. The questions that pass are added to Polymath and come with its next version.
3. You are thanked by name in the [credits](README.md#credits) in the README, in the notes of that version, and at the top of the file with your questions. You choose the name, and you can stay anonymous.

By sending questions in, you confirm that you wrote them, and you agree that they are published under Polymath's [MIT license](LICENSE), like the rest of the game.

## Anything else

Found a wrong answer, or something that does not work? Please [open an issue](https://github.com/doug445/polymath/issues). Pull requests are welcome too; `go test ./...` has to pass. For questions, a pull request adds a file to [`questions/`](questions), which this command makes from the spreadsheet:

```sh
polymath check polymath-questions.ods trains.txt
```
