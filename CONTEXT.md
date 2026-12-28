# Sonic Finance

A tracker for the money moving through a single household — what came in, what went out, and what it went on. It serves exactly one household: there is nothing to select, switch, or join.

## Language

**Household**:
The people sharing the space whose money this app tracks. There is only ever one, so it is never named or chosen.
_Avoid_: family, tenant, account, group

**Expense**:
Money leaving the household, on the date it left.
_Avoid_: spesa, cost, outgoing, purchase, payment, transaction

**Refunded**:
An Expense the household expects to be repaid for by someone outside it — money it has already paid out and will get back, at a time it does not know. A Refunded Expense still counts as spent on the month, day and Category it occurred under, but is left out of Budget, Estimate, Savings and Headroom — figures about what the household normally spends or keeps, not what left its account this month. Once the money comes back the Expense is marked received, with a date; that changes no figure, and nothing is recorded as Income (ADR-0017).
_Avoid_: reimbursed, reimbursable, recoverable, paid back

**Income**:
Money owed to or received by the household. An Income exists from the moment it is expected — an invoice sent, a payment promised — and becomes received when it has a payment date. Totals only ever count received Incomes.
_Avoid_: earning, revenue, incoming, deposit, transaction, invoice

**Client**:
Who an Income comes from — a freelance customer, an employer, or the relative who sent a gift. Named once and referenced, so the household can ask whether a particular one has paid.
_Avoid_: customer, source, payer, counterparty

**Item**:
Part of an Expense that belongs under a different Category than the Expense as a whole — a book bought during the grocery shop. Items are exceptions, always optional, and never have to account for the whole Expense: whatever they don't cover stays under the Expense's own Category. An Item may also record a quantity and a kg/lt/piece unit, and whether it was discounted — a passing markdown rather than its usual price. The Tracker derives a price per unit from these (amount ÷ quantity); it is never stored, so it can never drift from what was actually paid.
_Avoid_: line, line item, detail, product, row

**Recurring expense**:
A template that produces one ordinary Expense per calendar month. Once produced, the Expense is no different from a typed one. Incomes do not recur — this household's income varies month to month.
_Avoid_: subscription, schedule, standing order, repeat

**Category**:
A named bucket money is counted under when the household looks at where it went. Every Expense and Income has one; an Item may override an Expense's for part of the amount. A Category applies to Expenses, to Incomes, or to both — "Food" is never an Income and "Freelance" is never an Expense. Categories are a flat list. On Income screens the same concept is worded "income reason"; it is not a second field.
_Avoid_: tag, label, type, kind, type of payment

**Tag**:
A second, independent label an Expense, a Recurring expense or an Item may optionally carry alongside its Category — one at most, never a child of one specific Category, and never nested itself. The same Tag freely pairs with whichever Category an entry actually used it under; nothing links a Tag to a fixed parent. An Item's Tag is its own, independent of its Expense's (a new Item starts with the Expense's). In code, the API and the database it is still named `subcategory`.
_Avoid_: subcategory / sottocategoria (on screen), child category

**Spending intent**:
An optional, two-step judgment the household can attach to an Expense or Recurring expense, off by default behind a settings switch. First: was it a Necessity or a Desire. Only a Desire can then optionally be further marked Wise or Bullshit — a Necessity is judged on neither, since needing something isn't a question of whether buying it was a good call. A Category may carry its own default Spending intent, which seeds a new Expense's own value; once set, an Expense's Spending intent is its own and does not change if the Category's default changes later.
_Avoid_: tag (Tag already owns that word), judgment, classification, mark

**Base category**:
A Category the app itself depends on and therefore protects from renaming and deletion — "Freelance" and "Taxes" are what the yearly tax summary is computed from, "Investments" is what Budget, Target, and the yearly Estimate exclude, and "Gift" is what the spoiler blur resolves. They can be hidden from the pickers once you stop using them, but never renamed or removed. Only categories the code actually resolves are protected; every other Category is yours to add, rename, and archive freely.
_Avoid_: system category, built-in, default, reserved

**Gift**:
A Category, applying to both Expenses and Incomes, for money spent buying something for someone else or money received as one. An Expense under it is blurred by default wherever it appears in a list or grid, revealed by hovering or tapping it, so the amount isn't visible at a glance.
_Avoid_: present

**Holding**:
A specific stock, ETF, crypto asset, bond, or other investment vehicle the household buys and sells, named and typed from a short fixed list rather than free text — unlike Store, it must match exactly, because the portfolio percentage breakdown groups by it. Money moving in or out of one is recorded as an ordinary Expense or Income under the Investments base category. Quantity (on the Expense/Income) and current price (on the Holding itself) are both optional and always hand-typed — the app never fetches a price on its own — and drive the Titoli page's Quote possedute / Valore attuale / Pagato / Guadagno-perdita figures, computed at read time and never stored. A Holding with no current price set shows no value or gain/loss, only quantity and paid. A Holding also carries its own hand-typed quantity_adjustment, added to whatever its Expenses/Incomes sum to — a PAC's generated Expenses carry no quantity, so this is how the household corrects the total without opening every one of them by hand.
_Avoid_: asset, position, security, ticker, investment

**PAC**:
A Recurring expense whose Category is Investments and which also names a Holding — a fixed amount moved into the same investment on the same schedule every month. Both are required: naming Investments without a Holding, or a Holding without Investments, is not a PAC. The Recurring template itself does not carry a quantity — only the Holding rides along to each generated Expense — so a PAC's monthly Expenses start with no quantity until someone hand-types one on each; a PAC is a cash-flow habit, not a position size by default.
_Avoid_: recurring investment, DCA, dollar-cost averaging, subscription

**Tracker**:
A view over Items across every Expense, grouping the same Item (by name and Category) to show its price per unit at each purchase over time and where it was cheaper. Products are listed under their Category, and a whole Category or Tag can be charted at once, one line per product, to compare them. Never a record of its own — always computed from ordinary Expenses and Items, the same way Pending payment is a view over Incomes.
_Avoid_: price tracker, history, analytics

**Pending payment**:
Money the household is waiting for: an Income with no payment date, or a freelance Client who is usually billed by now and has not been. It is a view over Incomes, never a record of its own.
_Avoid_: receivable, debtor, outstanding invoice, arrears

**Tax year**:
The year a tax payment relates to, which is usually not the year it was paid — tax on 2026's income is paid during 2027. Recorded on tax Expenses so the yearly summary can attribute them to the income that caused them.
_Avoid_: fiscal year, accounting period

**Store**:
Where an Expense happened, remembered as free text rather than chosen from a fixed list. The Tracker shows it beside each purchase as typed (trimmed) and never groups by it, so two spellings of the same shop simply read as two shops.
_Avoid_: shop, merchant, vendor, place

**Payer**:
Which household member's money it is — whose account an Expense left, or whose pocket an Income landed in. Chosen from one short configured list shared by both, including options like "Both" and "Someone else". It is a label for recall: the app never computes who owes whom from it.
_Avoid_: person, user, owner, account holder, recipient, earner

**Payment method**:
How an Expense was paid — cash, credit card, debit card. Recorded only so the household can recognise the entry later. Applies to Expenses alone, and is unrelated to why an Income arrived.
_Avoid_: tender, payment type, type of payment, source

**Savings**:
The household's uninvested surplus: cumulative Income minus Expense, excluding the Investments category, since the household started using the app, plus a one-time starting balance for money saved before then. Always computed, never stored as a record of its own.
_Avoid_: balance, savings account, cash

**Budget**:
The trailing 12 completed months' median monthly Expense, excluding Investments — what the household typically spends. Always computed; never edited by hand. Distinct from the median Expense, Income, and Net the yearly report shows, which are scoped to that report's own calendar year rather than a rolling 12 months.
_Avoid_: average, spending limit

**Target**:
The Expense ceiling the household is aiming to stay under this month. Starts equal to Budget and stays there until the household deliberately changes it.
_Avoid_: budget, limit, cap

**Goal**:
How much the household wants to save each month, chosen by hand rather than computed. Distinct from Budget and Target, which are about Expenses, not savings.
_Avoid_: target, budget

**Net worth target**:
The total the household wants Savings plus its portfolio to reach, chosen by hand. Unlike Goal it names a destination rather than a monthly rate, and the years between here and it are projected from the median month's saving over the trailing year — or from Goal, until there is enough history to median. A projection, never a promise, on the same terms as Estimate.
_Avoid_: goal, savings goal, milestone

**Estimate**:
A projected figure for Income, Expenses, or tax for the rest of the year — this year's year-to-date growth against last year's at the same point (by whole completed months), applied to last year's full-year totals. Like every projection in the app (Net worth target's years, Headroom), not a cash-basis fact, and always labeled as a projection rather than shown alongside actuals unmarked.
_Avoid_: projection, forecast, prediction

**Contract**:
An amount the household expects to receive from a Client between two given months, used to compute how much should have arrived by now and how much is left to invoice. An Income counts toward a Contract only if it references one; an Income from that Client with no Contract is Extra — real money from them outside the agreed total.
_Avoid_: retainer, agreement, invoice schedule

**Reminder**:
A short household-labeled toggle for a manual action done outside the app — a bank transfer, a payment made by hand — and not tied to any Expense or Recurring expense. Turned on once it's done; reads as off again from the first of the next calendar month.
_Avoid_: alert, notification, task

**Planned purchase**:
Something the household intends to buy soon, with an amount, an optional Category, and a place in a household-ordered priority list. Not an Expense: no money has left. The app places each one, in priority order, in the first of the next few months whose accumulated Headroom covers it; one that fits in none of them is not a short-term purchase but a matter for Savings or a loan. Buying it turns it into an Expense and takes it off the list.
_Avoid_: wishlist, planned expense, scheduled expense

**Headroom**:
What a month leaves once its Expenses are paid and Goal is set aside — what Planned purchases are paid from. Goal is a buffer, not a debt: a month that leaves more than Goal keeps the difference; one that leaves less than Goal, or runs short by up to Goal, keeps nothing and loses nothing; only a shortfall beyond Goal is negative. Headroom accumulates from the last completed month's actual leftover, then adds each of the next six months, crossing into next year when it comes, each forecast from Income and spending around the same months last year, blended with this year's own record as it grows, plus what active Contracts still owe and the Recurring expenses due. A deficit carries forward until later months recover it. Investments count only as money leaving, never as money to spend. A projection, never a promise, on the same terms as Estimate.
_Avoid_: surplus, savings, available, free cash

**Emergency inbox**:
Where new Expenses and Incomes wait while the app cannot be reached — a small page off the tailnet that takes only those two, with no lists, totals or editing of past data. Nothing in it is a record yet: the app pulls each entry in at its next sync, as an ordinary Expense or Income, and empties the inbox of what it imported (ADR-0018). On screen it is "Inbox di emergenza", and what waits in it is a "registrazione" — never "voce", which is an Item.
_Avoid_: emergency mode, modalità emergenza (as its name), offline mode, queue, outbox

**Record**
Anything that is recorded in the app (expenses, incomes, clients, categories)

**actions sidebar**
The right sidebar with the form that adds/modifies records
