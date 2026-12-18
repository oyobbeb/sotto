| network | setting | median ms | p95 ms | single runs | first 3 s | concealed % | stretched % | STOI (worst) | wire kbps | frame | codec | send | network | buffer | not explained | mean | target | redone |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| ideal | software:  | **42.1** | 44.9 | 40 to 45 | 42 | 0.00 | 0.00 | 0.988 (0.988) | 84 | 10.0 | 6.4 | 0.2 | 0.0 | 25.7 | -0.2 | 42.1 | 20 | 0 |
| ideal | software: hpf | **47.0** | 556.7 | 42 to 48 | 44 | 0.00 | 0.00 | 0.862 (0.841) | 85 | 10.0 | 6.4 | 0.2 | 0.0 | 27.8 | 64.0 | 108.3 | 20 | 0 |
| | ^ delay found in only 87% of speech | | | | | | | | | | | | | | | | | |
| ideal | software: ns | **54.9** | 579.1 | 52 to 55 | 56 | 0.00 | 0.00 | 0.862 (0.857) | 84 | 10.0 | 6.4 | 0.2 | 0.0 | 30.2 | 71.4 | 118.2 | 20 | 0 |
| | ^ delay found in only 88% of speech | | | | | | | | | | | | | | | | | |
| ideal | software: aec | **57.9** | 548.9 | 54 to 59 | 56 | 0.00 | 0.00 | 0.869 (0.864) | 85 | 10.0 | 6.4 | 0.2 | 0.0 | 31.0 | 71.0 | 118.7 | 20 | 0 |
| | ^ delay found in only 86% of speech | | | | | | | | | | | | | | | | | |
| ideal | software: agc | **31.5** | 33.0 | 29 to 33 | 31 | 0.00 | 0.00 | 0.988 (0.987) | 85 | 10.0 | 6.4 | 0.2 | 0.0 | 14.1 | 0.5 | 31.3 | 20 | 0 |
| ideal | software: aec,ns,agc,hpf | **54.9** | 516.6 | 50 to 67 | 56 | 0.00 | 0.00 | 0.869 (0.865) | 85 | 10.0 | 6.4 | 0.3 | 0.0 | 23.4 | 71.8 | 111.9 | 20 | 0 |
| | ^ delay found in only 87% of speech | | | | | | | | | | | | | | | | | |

4 calls of 22 s per row, both directions measured. 2026-12-19 01:09, took 1m15s.
