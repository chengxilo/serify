# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule Customer.Json do
  @moduledoc """
  Field lookup for a decoded JSON object, as strict as the reference worker's.
  """

  @doc """
  The value of `key`, raising if the object lacks it. A key whose value is null
  is present: Go writes an empty list or map as null.
  """
  def field!(o, key) do
    case Map.fetch(o, key) do
      {:ok, v} -> v
      :error -> raise ArgumentError, "missing field #{key}"
    end
  end
end

defmodule Address do
  @moduledoc """
  Mirrors Address in examples/appdata/cases/.serify, nested in customer and
  order.

  A struct is its fields back to back in schema order — nothing frames it — so
  pack/1 returns a fragment and unpack/1 takes the rest of the buffer and hands
  back what it did not consume.
  """
  use WorkerLib.Serify.Model
  import Customer.Json, only: [field!: 2]

  defstruct recipient: "", street: "", city: "", country: "", postal_code: ""

  serify_field(:recipient, :string)
  serify_field(:street, :string)
  serify_field(:city, :string)
  serify_field(:country, :string)
  serify_field(:postal_code, :string)

  def pack(%__MODULE__{} = a) do
    Customer.Wire.str(a.recipient) <>
      Customer.Wire.str(a.street) <>
      Customer.Wire.str(a.city) <>
      Customer.Wire.str(a.country) <> Customer.Wire.str(a.postal_code)
  end

  def unpack(data) do
    {recipient, data} = Customer.Wire.take_str(data)
    {street, data} = Customer.Wire.take_str(data)
    {city, data} = Customer.Wire.take_str(data)
    {country, data} = Customer.Wire.take_str(data)
    {postal_code, data} = Customer.Wire.take_str(data)

    {%__MODULE__{
       recipient: recipient,
       street: street,
       city: city,
       country: country,
       postal_code: postal_code
     }, data}
  end

  def to_json(%__MODULE__{} = a) do
    %{
      "recipient" => a.recipient,
      "street" => a.street,
      "city" => a.city,
      "country" => a.country,
      "postal_code" => a.postal_code
    }
  end

  def from_json(o) do
    %__MODULE__{
      recipient: field!(o, "recipient"),
      street: field!(o, "street"),
      city: field!(o, "city"),
      country: field!(o, "country"),
      postal_code: field!(o, "postal_code")
    }
  end
end

defmodule Money do
  @moduledoc "Mirrors Money in examples/appdata/cases/.serify, nested in customer and order."
  use WorkerLib.Serify.Model
  import Customer.Json, only: [field!: 2]

  defstruct currency: "", amount_minor: 0

  serify_field(:currency, :string)
  serify_field(:amount_minor, :i64)

  def pack(%__MODULE__{} = m) do
    Customer.Wire.str(m.currency) <> <<m.amount_minor::signed-little-64>>
  end

  def unpack(data) do
    {currency, <<amount_minor::signed-little-64, rest::binary>>} = Customer.Wire.take_str(data)
    {%__MODULE__{currency: currency, amount_minor: amount_minor}, rest}
  end

  def to_json(%__MODULE__{} = m),
    do: %{"currency" => m.currency, "amount_minor" => m.amount_minor}

  def from_json(o) do
    %__MODULE__{
      currency: field!(o, "currency"),
      amount_minor: field!(o, "amount_minor")
    }
  end
end

defmodule Customer.Wire do
  @moduledoc """
  The two length-prefixed primitives customer needs, in the take/rest shape the
  nested structs above are written against. ledger.ex and signals.ex match their
  whole layout in one bitstring pattern instead, which customer's four
  variable-length collections rule out.
  """

  @doc "u32 byte length, then the UTF-8 bytes."
  def str(s), do: <<byte_size(s)::little-32, s::binary>>

  @doc "Read one length-prefixed string, returning it and the rest of the buffer."
  def take_str(<<n::little-32, s::binary-size(n), rest::binary>>), do: {s, rest}

  @doc "Read `n` items with `fun`, returning them in order and the rest of the buffer."
  def take_n(data, n, fun), do: take_n(data, n, fun, [])

  defp take_n(data, 0, _fun, acc), do: {Enum.reverse(acc), data}

  defp take_n(data, n, fun, acc) do
    {item, rest} = fun.(data)
    take_n(rest, n - 1, fun, [item | acc])
  end
end

defmodule CustomerRecord do
  @moduledoc """
  Mirrors Customer in examples/appdata/cases/.serify — a store account.

  The suite's only type with two formats: `binary` is a layout written
  by hand below, `json` goes through OTP 27's `:json`. Both declare
  `oracle: semantic`, since a byte oracle would make every worker
  reproduce Go's HTML escaping.

  It is also this worker's first model with nested structs, and the binding
  takes them without help: `:struct` names the module, `{:list, :struct}` and
  `{:map, {:struct, _}}` name it for their elements.

  Nothing here needs the float care telemetry does. customer's only float is
  `fraud_score`, whose cases stay inside what a BEAM float can hold — the NaN
  and infinity that keep telemetry out of this worker never appear.

  Go is the --ref language and owns the byte layout; see examples/appdata/go/wire.go.
  """
  use WorkerLib.Serify.Model

  alias Customer.Wire
  import Customer.Json, only: [field!: 2]

  defstruct customer_id: 0,
            email: "",
            display_name: "",
            age: 0,
            email_verified: false,
            fraud_score: 0.0,
            loyalty_points: 0,
            signup_ts: 0,
            avatar_sha256: "",
            pin: [],
            referral_code: nil,
            store_credit: %Money{},
            shipping_addresses: [],
            address_book: %{},
            wishlist_skus: [],
            preferences: %{}

  serify_field(:customer_id, :u64)
  serify_field(:email, :string)
  serify_field(:display_name, :string)
  serify_field(:age, :u8)
  serify_field(:email_verified, :bool)
  serify_field(:fraud_score, :f32)
  serify_field(:loyalty_points, :u32)
  serify_field(:signup_ts, :i64)
  serify_field(:avatar_sha256, :bytes)
  serify_field(:pin, {:array, :u8})
  serify_field(:referral_code, {:optional, :string})
  serify_field(:store_credit, :struct, module: Money)
  serify_field(:shipping_addresses, {:list, :struct}, module: Address)
  serify_field(:address_book, :map, of: {:struct, Address})
  serify_field(:wishlist_skus, {:list, :string})
  serify_field(:preferences, :map, of: :string)

  def marshal(%__MODULE__{} = c) do
    verified = if c.email_verified, do: 1, else: 0

    # optional<string>: a presence flag, then the value if present. An empty
    # string is present, which is why the flag cannot be inferred from it.
    referral =
      case c.referral_code do
        nil -> <<0>>
        s -> <<1>> <> Wire.str(s)
      end

    # Entry order is the collection's own: customer declares `oracle: semantic`.
    book =
      Enum.map_join(c.address_book, fn {k, a} -> Wire.str(k) <> Address.pack(a) end)

    prefs = Enum.map_join(c.preferences, fn {k, v} -> Wire.str(k) <> Wire.str(v) end)

    # array<T,N> carries no count: N is fixed by the schema.
    <<c.customer_id::little-64>> <>
      Wire.str(c.email) <>
      Wire.str(c.display_name) <>
      <<c.age::8, verified::8, c.fraud_score::little-float-32, c.loyalty_points::little-32,
        c.signup_ts::signed-little-64, byte_size(c.avatar_sha256)::little-32,
        c.avatar_sha256::binary>> <>
      :erlang.list_to_binary(c.pin) <>
      referral <>
      Money.pack(c.store_credit) <>
      <<length(c.shipping_addresses)::little-32>> <>
      Enum.map_join(c.shipping_addresses, &Address.pack/1) <>
      <<map_size(c.address_book)::little-32>> <>
      book <>
      <<length(c.wishlist_skus)::little-32>> <>
      Enum.map_join(c.wishlist_skus, &Wire.str/1) <>
      <<map_size(c.preferences)::little-32>> <> prefs
  end

  def unmarshal(data) do
    <<customer_id::little-64, rest::binary>> = data
    {email, rest} = Wire.take_str(rest)
    {display_name, rest} = Wire.take_str(rest)

    <<age::8, verified::8, fraud_score::little-float-32, loyalty_points::little-32,
      signup_ts::signed-little-64, avatar_len::little-32, avatar_sha256::binary-size(avatar_len),
      pin::binary-size(4), has_referral::8, rest::binary>> = rest

    {referral_code, rest} =
      if has_referral == 0, do: {nil, rest}, else: Wire.take_str(rest)

    {store_credit, rest} = Money.unpack(rest)

    <<n_addrs::little-32, rest::binary>> = rest
    {shipping_addresses, rest} = Wire.take_n(rest, n_addrs, &Address.unpack/1)

    <<n_book::little-32, rest::binary>> = rest

    {book_pairs, rest} =
      Wire.take_n(rest, n_book, fn d ->
        {k, d} = Wire.take_str(d)
        {a, d} = Address.unpack(d)
        {{k, a}, d}
      end)

    <<n_skus::little-32, rest::binary>> = rest
    {wishlist_skus, rest} = Wire.take_n(rest, n_skus, &Wire.take_str/1)

    <<n_prefs::little-32, rest::binary>> = rest

    {pref_pairs, _rest} =
      Wire.take_n(rest, n_prefs, fn d ->
        {k, d} = Wire.take_str(d)
        {v, d} = Wire.take_str(d)
        {{k, v}, d}
      end)

    %__MODULE__{
      customer_id: customer_id,
      email: email,
      display_name: display_name,
      age: age,
      email_verified: verified != 0,
      fraud_score: fraud_score,
      loyalty_points: loyalty_points,
      signup_ts: signup_ts,
      avatar_sha256: avatar_sha256,
      pin: :erlang.binary_to_list(pin),
      referral_code: referral_code,
      store_credit: store_credit,
      shipping_addresses: shipping_addresses,
      address_book: Map.new(book_pairs),
      wishlist_skus: wishlist_skus,
      preferences: Map.new(pref_pairs)
    }
  end

  @doc """
  `bytes` is base64 and the 64-bit integers are JSON numbers: that is what the
  reference worker's `[]byte` and `uint64` marshal to, and the semantic oracle
  decodes our output with it. Elixir integers are arbitrary-precision, so max
  uint64 needs none of the care the other dynamic languages spend on it.
  """
  def to_json(%__MODULE__{} = c) do
    o = %{
      "customer_id" => c.customer_id,
      "email" => c.email,
      "display_name" => c.display_name,
      "age" => c.age,
      "email_verified" => c.email_verified,
      "fraud_score" => c.fraud_score,
      "loyalty_points" => c.loyalty_points,
      "signup_ts" => c.signup_ts,
      "avatar_sha256" => Base.encode64(c.avatar_sha256),
      "pin" => c.pin,
      # Erlang's :json spells JSON null as the atom :null and renders any other
      # atom as a string, so Elixir's nil would go out as "nil".
      "referral_code" => if(c.referral_code == nil, do: :null, else: c.referral_code),
      "store_credit" => Money.to_json(c.store_credit),
      "shipping_addresses" => Enum.map(c.shipping_addresses, &Address.to_json/1),
      "address_book" => Map.new(c.address_book, fn {k, a} -> {k, Address.to_json(a)} end),
      "wishlist_skus" => c.wishlist_skus,
      "preferences" => c.preferences
    }

    :erlang.iolist_to_binary(:json.encode(o))
  end

  def from_json(data) do
    o = :json.decode(negative_zero_as_float(data))

    %__MODULE__{
      customer_id: field!(o, "customer_id"),
      email: field!(o, "email"),
      display_name: field!(o, "display_name"),
      age: field!(o, "age"),
      email_verified: field!(o, "email_verified"),
      # A JSON number is a double; narrow it the way the wire does, so a float32
      # field holds a value float32 can actually represent.
      fraud_score: narrow_f32(field!(o, "fraud_score")),
      loyalty_points: field!(o, "loyalty_points"),
      signup_ts: field!(o, "signup_ts"),
      avatar_sha256: Base.decode64!(field!(o, "avatar_sha256")),
      pin: field!(o, "pin"),
      referral_code: unnull(field!(o, "referral_code")),
      store_credit: Money.from_json(field!(o, "store_credit")),
      shipping_addresses: Enum.map(field!(o, "shipping_addresses"), &Address.from_json/1),
      address_book: Map.new(field!(o, "address_book"), fn {k, a} -> {k, Address.from_json(a)} end),
      wishlist_skus: field!(o, "wishlist_skus"),
      preferences: field!(o, "preferences")
    }
  end

  # The other half: :json.decode hands back :null, which is not Elixir's nil.
  defp unnull(:null), do: nil
  defp unnull(v), do: v

  # Go writes a float32 negative zero as -0, which :json reads as the integer 0,
  # dropping the sign that is part of the float's value; written -0.0 it stays a
  # float. An :integer decoder cannot help: :json hands it "0" for -0.
  defp negative_zero_as_float(data) do
    Regex.replace(~r/"fraud_score"\s*:\s*-0(?=\s*[,}])/, data, ~S("fraud_score":-0.0))
  end

  # `:json` hands back an integer for a whole number, and 0 is one of
  # fraud_score's cases.
  defp narrow_f32(v) when is_integer(v), do: narrow_f32(v * 1.0)

  defp narrow_f32(v) do
    <<f::little-float-32>> = <<v::little-float-32>>
    f
  end
end
