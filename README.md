# go-archcheck

`archcheck` checks a Go module against its architecture model.
The model defines layers, components, permitted dependencies, and rules for imports and symbols.
The checker can also require a design record for each structural change to the model.

## Install and run

See the [installation steps](docs/check-module.md#install) and the [steps to check your module](docs/check-module.md#run-the-check).

## Documentation

- [Learn to check a small Go module](docs/tutorial.md)
- [Check an existing Go module](docs/check-module.md)
- [Model, checks, records, and command reference](docs/model.md)
- [Reasons for the checker design](docs/decisions/README.md)
- [The model of this repository](architecture/model.yaml)
- [LilRÆ](https://github.com/openrae/lilrae)

## Contribute

See [`CONTRIBUTING.md`](CONTRIBUTING.md), [`SECURITY.md`](SECURITY.md) and the [code of conduct](CODE_OF_CONDUCT.md).

## License

[MIT](LICENSE)
