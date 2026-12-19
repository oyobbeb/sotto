| network | setting | median ms | p95 ms | single runs | first 3 s | concealed % | stretched % | STOI (worst) | listening, speech (worst) | listening, all | wire kbps | frame | codec | send | network | buffer | not explained | mean | target | redone |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| ideal | software:  | **40.5** | 42.0 | 39 to 42 | 40 | 0.00 | 0.00 | 0.988 (0.988) | not asked |  | 84 | 10.0 | 6.4 | 0.2 | 0.0 | 24.2 | -0.5 | 40.3 | 20 | 0 |
| ideal | software: hpf | **45.5** | 567.7 | 43 to 49 | 45 | 0.00 | 0.02 | 0.856 (0.847) | not asked |  | 85 | 10.0 | 6.4 | 0.2 | 0.0 | 26.2 | 68.0 | 110.8 | 20 | 0 |
| | ^ delay found in only 87% of speech | | | | | | | | | | | | | | | | | | | |
| ideal | software: ns | **53.5** | 572.0 | 38 to 55 | 46 | 0.00 | 0.00 | 0.859 (0.840) | not asked |  | 84 | 10.0 | 6.4 | 0.3 | 0.0 | 22.8 | 73.8 | 113.2 | 20 | 0 |
| | ^ delay found in only 87% of speech | | | | | | | | | | | | | | | | | | | |
| ideal | software: aec | **47.9** | 552.8 | 41 to 49 | 45 | 0.00 | 0.00 | 0.851 (0.813) | not asked |  | 85 | 10.0 | 6.4 | 0.3 | 0.0 | 19.6 | 72.0 | 108.3 | 20 | 0 |
| | ^ delay found in only 88% of speech | | | | | | | | | | | | | | | | | | | |
| ideal | software: agc | **31.5** | 33.0 | 29 to 33 | 31 | 0.00 | 0.00 | 0.988 (0.988) | not asked |  | 85 | 10.0 | 6.4 | 0.3 | 0.0 | 13.9 | 0.6 | 31.2 | 20 | 0 |
| ideal | software: aec,ns,agc,hpf | **57.6** | 558.8 | 53 to 62 | 58 | 0.00 | 0.00 | 0.868 (0.866) | not asked |  | 85 | 10.0 | 6.4 | 0.4 | 0.0 | 23.6 | 78.4 | 118.8 | 20 | 0 |
| | ^ delay found in only 84% of speech | | | | | | | | | | | | | | | | | | | |

4 calls of 22 s per row, both directions measured. 2026-12-19 04:40, took 1m9s.
