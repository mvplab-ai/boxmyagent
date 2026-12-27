# Your first sandbox

A sandbox is a separate place to run code. Learn in a browser, run real Python tests or practice reading results at your own pace.

## Choose one path

You can start with any row. No AI account, model or GPU is needed for this example.

| I want to… | I have… | Start here |
| --- | --- | --- |
| See the idea without installing anything | A browser and this site | [Try the cart](home.md) and follow the shipping exercise below. |
| Run real Python tests automatically | A Linux machine or a Mac with a prepared Podman machine | [Try the bundled demo](install.md#run-the-bundled-demo). It leaves no service behind. |
| Run the tests and keep the report myself | A terminal, the sample and a temporary or existing controller | [Unpack the kit](install.md#unpack-the-sample-and-sdks) and [run the quickstart](quickstart.md). |
| Practice and check my answers | Just this page, a CLI or an earlier run ID | [Pick an exercise](practice.md). Each one lists what it needs. |

For either real run, start with the [self-hosted alpha](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.2) and [verify your installer](install.md#install-with-curl). There is no need to build the project from source.

Prefer to watch first? Open the [guided demos](demos.md). To see where your files go, follow the [diagrams](diagrams.md).

## Try the cart in your browser

Open the [homepage](home.md) and find the shipping buttons under **One checkout, two results**. If you were given an offline site folder, open its top-level `index.html` in a browser. Changing the fee and downloading the sample require JavaScript.

The cart contains a $5 item and a $7 item. The original calculation adds the prices. The patch also adds the shipping fee. Before you click each button, predict the total.

1. Choose **$0**. Both calculations give $12. A test with free shipping alone would miss the bug.
2. Choose **$3**. The customer should pay $15. The original still gives $12, while the patch gives $15.
3. Choose **$8**. The correct total changes to $20. A patch that always adds $3 would fail this case.
4. Select **Download sample**. Open `boxmyagent-sample.xml` in a text editor. Look for the selected shipping value and the number of failures.

The browser compares two versions of the calculation at one fee. With $8 selected, one version fails. With $0 selected, both pass. The browser computes these examples locally. It never uploads a checkout, starts a Linux process or issues a run ID.

## What changes in a real run?

Imagine you want to try a change without letting the program edit your original working directory. The command-line tool selects a copy of your files. A service called the **controller** prepares a Linux **guest** to run the command inside a separate workspace. You choose which result files the controller should keep.

| Place | In the cart example | What remains afterward |
| --- | --- | --- |
| Your computer | You edit a temporary copy of `tests/test_total.py`. | That copy and any reports you download, until you remove them or close the temporary demo shell. |
| Guest workspace | Python reads the copied code and writes `reports/tests.xml`. | The quickstart removes this temporary workspace after collecting the report. |
| Controller | It records the run, captures output and saves the requested file. | You can use the run ID to retrieve a retained report while the controller and its data remain available. |

In the manual quickstart, you control when to stop and save the reports. The automatic demo performs both runs and removes its temporary reports and keys at the end.

The real example runs **one version of the code at two fees**, free shipping and $3 shipping. Run the original first, then the fix. Each submission gets its own ID. Changing the browser fee does not edit the Python files.

## What counts as success?

You understand the first example when you can explain how a failed test and a successful report download can happen together. The command found a bug. The controller kept the evidence. The temporary workspace could then be removed.

For a first real run, use only the trusted sample. Different runtimes provide different isolation. A development sandbox shares the host kernel. Keep keys and personal files outside the selected folder and read the [security guide](security.md) before trying other people's code.

## Take the next step

- **Ready to run it?** Open the [quickstart](quickstart.md) and choose a single setup.
- **Something failed?** Use [your first error](first-error.md) to match the symptom to the next safe check.
- **Want to test your understanding?** Try [the practice problems and answer key](practice.md).
- **A word is unfamiliar?** The [glossary](glossary.md) starts with the parts of a single run.
