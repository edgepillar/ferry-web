use super::*;

fn key(byte: u8) -> Pubkey {
    Pubkey::new_from_array([byte; 32])
}

#[test]
fn system_instructions_keep_their_wire_bytes_and_account_flags() {
    // Independent of the SDK serializer. Solana's system program decodes a
    // little-endian u32 discriminant followed by the fixed-width arguments.
    let payer = key(1);
    let escrow = key(2);
    let owner = key(3);
    let amount = 0x0102_0304_0506_0708u64;
    let space = 146u64;
    let create = system_instruction::create_account(&payer, &escrow, amount, space, &owner);
    let transfer = system_instruction::transfer(&payer, &escrow, amount);
    let allocate = system_instruction::allocate(&escrow, space);
    let assign = system_instruction::assign(&escrow, &owner);

    for ix in [&create, &transfer, &allocate, &assign] {
        assert_eq!(ix.program_id, system_program::ID);
        assert!(ix.accounts.iter().all(|m| m.is_writable));
    }
    for ix in [&create, &transfer] {
        assert_eq!(ix.accounts.len(), 2);
        assert_eq!(ix.accounts[0].pubkey, payer);
        assert!(ix.accounts[0].is_signer);
        assert_eq!(ix.accounts[1].pubkey, escrow);
    }
    assert!(create.accounts[1].is_signer);
    assert!(!transfer.accounts[1].is_signer);
    for ix in [&allocate, &assign] {
        assert_eq!(ix.accounts.len(), 1);
        assert_eq!(ix.accounts[0].pubkey, escrow);
        assert!(ix.accounts[0].is_signer);
    }
    assert_eq!(
        create.data,
        [
            0u32.to_le_bytes().as_slice(),
            &amount.to_le_bytes(),
            &space.to_le_bytes(),
            owner.as_ref(),
        ]
        .concat()
    );
    assert_eq!(
        transfer.data,
        [2u32.to_le_bytes().as_slice(), &amount.to_le_bytes()].concat()
    );
    assert_eq!(
        allocate.data,
        [8u32.to_le_bytes().as_slice(), &space.to_le_bytes()].concat()
    );
    assert_eq!(
        assign.data,
        [1u32.to_le_bytes().as_slice(), owner.as_ref()].concat()
    );
}

#[test]
fn escrow_layout_round_trips_through_the_program_reader() {
    let program = key(9);
    let swap = [7u8; 32];
    let (address, bump) = Pubkey::find_program_address(&[b"htlc", &swap], &program);
    let mut bytes = [0u8; 146];
    bytes[0] = 1;
    bytes[1..33].copy_from_slice(&swap);
    bytes[33..65].fill(1);
    bytes[65..97].fill(2);
    bytes[97..105].copy_from_slice(&123456789u64.to_le_bytes());
    bytes[105..137].fill(4);
    bytes[137..145].copy_from_slice(&1900000000i64.to_le_bytes());
    bytes[145] = bump;
    let mut balance = 123456999;
    let account = AccountInfo::new(
        &address,
        false,
        true,
        &mut balance,
        &mut bytes,
        &program,
        false,
    );
    let state = load(&program, &account).unwrap();
    assert_eq!(state.initiator, key(1));
    assert_eq!(state.receiver, key(2));
    assert_eq!(state.amount, 123456789);
    assert_eq!(state.hashlock, [4; 32]);
    assert_eq!(state.timelock, 1900000000);
    assert_eq!(account.lamports(), 123456999);
}

#[test]
fn instruction_framing_is_unchanged() {
    let program = key(9);
    for input in [&[][..], &[0], &[1], &[1, 0], &[1, 2, 0], &[2, 1], &[3]] {
        assert_eq!(
            process_instruction(&program, &[], input),
            Err(ProgramError::InvalidInstructionData)
        );
    }
    for input in [vec![0u8; 113], vec![1, 1, 7], vec![2]] {
        assert_eq!(
            process_instruction(&program, &[], &input),
            Err(ProgramError::NotEnoughAccountKeys)
        );
    }
}

#[test]
fn closing_pays_the_amount_and_returns_the_rent() {
    let owner = key(9);
    let (a, b, c) = (key(1), key(2), key(3));
    let (mut total, mut paid, mut rent) = (105, 3, 10);
    let mut data = [1u8; 146];
    let escrow = AccountInfo::new(&a, false, true, &mut total, &mut data, &owner, false);
    let receiver = AccountInfo::new(&b, false, true, &mut paid, &mut [], &owner, false);
    let payer = AccountInfo::new(&c, false, true, &mut rent, &mut [], &owner, false);
    close_to(&escrow, 100, &receiver, &payer).unwrap();
    assert_eq!(
        (escrow.lamports(), receiver.lamports(), payer.lamports()),
        (0, 103, 15)
    );
    assert!(escrow.try_borrow_data().unwrap().iter().all(|b| *b == 0));
}

#[test]
fn refund_credits_the_same_account_once() {
    let owner = key(9);
    let (a, b) = (key(1), key(2));
    let (mut total, mut paid) = (105, 3);
    let mut data = [1u8; 146];
    let escrow = AccountInfo::new(&a, false, true, &mut total, &mut data, &owner, false);
    let payer = AccountInfo::new(&b, false, true, &mut paid, &mut [], &owner, false);
    close_to(&escrow, 0, &payer, &payer).unwrap();
    assert_eq!((escrow.lamports(), payer.lamports()), (0, 108));
}
