// Command abi-example demonstrates an offline ERC-20 transfer calldata round trip.
package main

import (
	"fmt"
	"log"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

func main() {
	const definition = `[{"type":"function","name":"transfer","inputs":[{"name":"to","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[{"type":"bool"}]}]`
	contract, err := abi.JSON(strings.NewReader(definition))
	if err != nil {
		log.Fatal(err)
	}
	to := common.HexToAddress("0x1111111111111111111111111111111111111111")
	amount := big.NewInt(1000000)
	data, err := contract.Pack("transfer", to, amount)
	if err != nil {
		log.Fatal(err)
	}
	method, err := contract.MethodById(data[:4])
	if err != nil {
		log.Fatal(err)
	}
	args, err := method.Inputs.Unpack(data[4:])
	if err != nil {
		log.Fatal(err)
	}
	if method.Name != "transfer" || args[0].(common.Address) != to || args[1].(*big.Int).Cmp(amount) != 0 {
		log.Fatal("round-trip mismatch")
	}
	fmt.Printf("selector=%x method=%s to=%s amount=%s\n", data[:4], method.Name, args[0], args[1])
}
