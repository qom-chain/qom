package types_test

import "strings"

func stringsReader(s string) *strings.Reader { return strings.NewReader(s) }

// copy of precompiles/pq/pqauth/abi.json (x/vm/types cannot import the precompile package)
const pqABIJSON = `[
  {
    "type": "function",
    "name": "register",
    "stateMutability": "nonpayable",
    "inputs": [
      {"name": "pubKey", "type": "bytes"},
      {"name": "popSignature", "type": "bytes"}
    ],
    "outputs": []
  },
  {
    "type": "function",
    "name": "registerAndOpenWindow",
    "stateMutability": "nonpayable",
    "inputs": [
      {"name": "pubKey", "type": "bytes"},
      {"name": "popSignature", "type": "bytes"}
    ],
    "outputs": []
  },
  {
    "type": "function",
    "name": "rotate",
    "stateMutability": "nonpayable",
    "inputs": [
      {"name": "newPubKey", "type": "bytes"},
      {"name": "oldSignature", "type": "bytes"},
      {"name": "newSignature", "type": "bytes"}
    ],
    "outputs": []
  },
  {
    "type": "function",
    "name": "openEVMWindow",
    "stateMutability": "nonpayable",
    "inputs": [
      {"name": "signature", "type": "bytes"}
    ],
    "outputs": []
  },
  {
    "type": "function",
    "name": "openEVMWindowCapped",
    "stateMutability": "nonpayable",
    "inputs": [
      {"name": "signature", "type": "bytes"},
      {"name": "maxTxCount", "type": "uint64"},
      {"name": "maxValue", "type": "uint256"},
      {"name": "maxValuePerTx", "type": "uint256"},
      {"name": "allowedTargets", "type": "address[]"}
    ],
    "outputs": []
  },
  {
    "type": "function",
    "name": "openEVMWindowSession",
    "stateMutability": "nonpayable",
    "inputs": [
      {"name": "signature", "type": "bytes"},
      {"name": "duration", "type": "uint64"},
      {"name": "maxTxCount", "type": "uint64"},
      {"name": "maxValue", "type": "uint256"},
      {"name": "maxValuePerTx", "type": "uint256"},
      {"name": "allowedTargets", "type": "address[]"}
    ],
    "outputs": []
  },
  {
    "type": "function",
    "name": "closeEVMWindow",
    "stateMutability": "nonpayable",
    "inputs": [
      {"name": "signature", "type": "bytes"}
    ],
    "outputs": []
  },
  {
    "type": "function",
    "name": "isRegistered",
    "stateMutability": "view",
    "inputs": [
      {"name": "account", "type": "address"}
    ],
    "outputs": [
      {"name": "", "type": "bool"}
    ]
  },
  {
    "type": "function",
    "name": "pubkey",
    "stateMutability": "view",
    "inputs": [
      {"name": "account", "type": "address"}
    ],
    "outputs": [
      {"name": "", "type": "bytes"}
    ]
  },
  {
    "type": "function",
    "name": "windowOpenUntil",
    "stateMutability": "view",
    "inputs": [
      {"name": "account", "type": "address"}
    ],
    "outputs": [
      {"name": "", "type": "uint64"}
    ]
  },
  {
    "type": "function",
    "name": "windowCaps",
    "stateMutability": "view",
    "inputs": [
      {"name": "account", "type": "address"}
    ],
    "outputs": [
      {"name": "open", "type": "bool"},
      {"name": "capped", "type": "bool"},
      {"name": "expiryHeight", "type": "uint64"},
      {"name": "txRemaining", "type": "uint64"},
      {"name": "valueRemaining", "type": "uint256"},
      {"name": "maxValuePerTx", "type": "uint256"},
      {"name": "allowedTargets", "type": "address[]"}
    ]
  },
  {
    "type": "function",
    "name": "params",
    "stateMutability": "view",
    "inputs": [],
    "outputs": [
      {"name": "windowDuration", "type": "uint64"},
      {"name": "restrictCosmosPrecompiles", "type": "bool"}
    ]
  },
  {
    "type": "event",
    "name": "Registered",
    "inputs": [
      {"name": "account", "type": "address", "indexed": true},
      {"name": "pubKey", "type": "bytes", "indexed": false}
    ]
  },
  {
    "type": "event",
    "name": "WindowOpened",
    "inputs": [
      {"name": "account", "type": "address", "indexed": true},
      {"name": "expiryHeight", "type": "uint64", "indexed": false}
    ]
  },
  {
    "type": "event",
    "name": "Rotated",
    "inputs": [
      {"name": "account", "type": "address", "indexed": true},
      {"name": "newPubKey", "type": "bytes", "indexed": false}
    ]
  },
  {
    "type": "event",
    "name": "WindowCapsSet",
    "anonymous": false,
    "inputs": [
      {"name": "account", "type": "address", "indexed": true},
      {"name": "maxTxCount", "type": "uint64", "indexed": false},
      {"name": "maxValue", "type": "uint256", "indexed": false},
      {"name": "maxValuePerTx", "type": "uint256", "indexed": false},
      {"name": "allowedTargets", "type": "address[]", "indexed": false}
    ]
  },
  {
    "type": "event",
    "name": "WindowClosed",
    "anonymous": false,
    "inputs": [
      {"name": "account", "type": "address", "indexed": true},
      {"name": "closedAtHeight", "type": "uint64", "indexed": false}
    ]
  }
]`
