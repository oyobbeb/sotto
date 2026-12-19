| network | setting | median ms | p95 ms | single runs | first 3 s | concealed % | packets lost % | stretched % | STOI (worst) | listening, speech (worst) | listening, all | wire kbps | frame | codec | send | network | buffer | not explained | mean | target | redone |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| turn | own player, 5 ms packets | **17.9** | 34.9 | 15 to 27 | 20 | 1.02 | 0.00 | 0.07 | 0.987 (0.977) | 4.46 (4.29) | 4.48 | 149 | 5.0 | 2.5 | 0.1 | 5.2 | 7.8 | 0.3 | 21.0 | 8 | 0 |
| turn-emulated | own player, 5 ms packets | **16.6** | 18.0 | 15 to 18 | 16 | 0.16 | 0.00 | 0.02 | 0.991 (0.987) | 4.51 (4.39) | 4.50 | 142 | 5.0 | 2.5 | 0.1 | 4.7 | 4.1 | 0.1 | 16.6 | 4 | 0 |
| turn | as it comes, 20 ms packets | **63.2** | 69.8 | 54 to 70 | 61 | 0.00 | 0.00 | 0.02 | 0.990 (0.989) | 4.17 (4.03) | 4.45 | 60 | 20.0 | 6.4 | 0.5 | 4.8 | 31.0 | 0.2 | 62.9 | 22 | 0 |
| turn-emulated | as it comes, 20 ms packets | **64.6** | 71.6 | 52 to 72 | 66 | 0.00 | 0.00 | 0.00 | 0.991 (0.990) | 4.17 (4.12) | 4.46 | 59 | 20.0 | 6.4 | 0.5 | 4.8 | 33.1 | 0.1 | 64.8 | 20 | 0 |

8 calls of 26 s per row, both directions measured. 2026-12-19 15:30, took 7m53s.
